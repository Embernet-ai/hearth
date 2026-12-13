package api

// Mail on the company's own mail server as tools: list the folders, read, search and archive, and send, as the person whose
// mailbox it is. An agent token has no mailbox, so it is told to connect one. A message is archived, never deleted, and the tools
// never return a password.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/mail"
)

// MailStore is the mailbox as the tools use it. *mail.Service satisfies it.
type MailStore interface {
	Folders(ctx context.Context, org, principal string) ([]mail.Folder, error)
	List(ctx context.Context, org, principal, folder string, offset, limit int) ([]mail.Summary, int, error)
	Read(ctx context.Context, org, principal, folder string, uid uint32) (mail.Message, error)
	Search(ctx context.Context, org, principal, folder, text string, from, to time.Time, limit int) ([]mail.Summary, error)
	Archive(ctx context.Context, org, principal, folder string, uid uint32) error
	Send(ctx context.Context, org, principal string, o mail.Outgoing) error
}

// WithMailbox switches the mail tools on. Nil leaves them off.
func (s *Service) WithMailbox(m MailStore) *Service { s.mbx = m; return s }

func mailLines(list []mail.Summary) string {
	var b strings.Builder
	for _, m := range list {
		flag := " "
		if !m.Seen {
			flag = "*"
		}
		fmt.Fprintf(&b, "%s uid=%d %s | %s | %s\n", flag, m.UID, m.Date.Format("2006-01-02 15:04"), m.From, m.Subject)
	}
	if b.Len() == 0 {
		return "No messages."
	}
	return b.String()
}

func (s *Service) mailTools() []appTool {
	folder := p("string", "The folder, for example Inbox or Archive. Default Inbox.")
	return []appTool{
		{name: "mail_folders", desc: "The folders of your mailbox on the company mail server, with how many messages are unread in each.",
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				fs, err := s.mbx.Folders(ctx, c.OrgID, c.AgentID)
				if err != nil {
					return "", err
				}
				var b strings.Builder
				for _, f := range fs {
					fmt.Fprintf(&b, "- %s: %d messages, %d unread\n", f.Name, f.Total, f.Unseen)
				}
				return b.String(), nil
			}},
		{name: "mail_list", desc: "One page of a folder of your mailbox, newest first. A star marks a message you have not read. Use the uid with mail_read.",
			props: map[string]any{"folder": folder, "offset": p("integer", "How many of the newest to skip."), "limit": p("integer", "Page size, up to 100. Default 25.")},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				off, _ := argInt(a, "offset")
				lim, ok := argInt(a, "limit")
				if !ok || lim <= 0 || lim > 100 {
					lim = 25
				}
				list, total, err := s.mbx.List(ctx, c.OrgID, c.AgentID, argStr(a, "folder"), off, lim)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("%d messages in the folder.\n%s", total, mailLines(list)), nil
			}},
		{name: "mail_read", desc: "Read one message of your mailbox by uid, and mark it read.",
			props: map[string]any{"folder": folder, "uid": p("integer", "The uid from mail_list.")}, required: []string{"uid"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				uid, _ := argInt(a, "uid")
				m, err := s.mbx.Read(ctx, c.OrgID, c.AgentID, argStr(a, "folder"), uint32(uid))
				if err != nil {
					return "", err
				}
				att := ""
				if len(m.Attachments) > 0 {
					att = "\nAttachments: " + strings.Join(m.Attachments, ", ")
				}
				return fmt.Sprintf("From: %s\nTo: %s\nSubject: %s\nDate: %s%s\n\n%s", m.From, strings.Join(m.To, ", "), m.Subject, m.Date.Format(time.RFC1123Z), att, m.Text), nil
			}},
		{name: "mail_search", desc: "Search a folder of your mailbox for words in the subject, the sender or the body, newest first.",
			props:    map[string]any{"folder": folder, "text": p("string", "The words to find."), "from": p("string", "Earliest date, YYYY-MM-DD."), "to": p("string", "Latest date, YYYY-MM-DD.")},
			required: []string{"text"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				var from, to time.Time
				if t := day(a, "from", false); t != nil {
					from = *t
				}
				if t := day(a, "to", true); t != nil {
					to = *t
				}
				list, err := s.mbx.Search(ctx, c.OrgID, c.AgentID, argStr(a, "folder"), argStr(a, "text"), from, to, 50)
				if err != nil {
					return "", err
				}
				return mailLines(list), nil
			}},
		{name: "mail_send", write: true, desc: "Send a message from your own address on the company mail server. It is written to the audit log by address and subject.",
			props:    map[string]any{"to": strArr("Addresses to send to."), "cc": strArr("Addresses to copy."), "subject": p("string", "The subject."), "body": p("string", "The message, plain text.")},
			required: []string{"to", "body"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				err := s.mbx.Send(ctx, c.OrgID, c.AgentID, mail.Outgoing{To: argStrs(a, "to"), Cc: argStrs(a, "cc"), Subject: argStr(a, "subject"), Body: argStr(a, "body")})
				if err != nil {
					return "", err
				}
				return "Sent.", nil
			}},
		{name: "mail_archive", write: true, desc: "Move a message to the Archive folder by uid. Nothing is deleted.",
			props: map[string]any{"folder": folder, "uid": p("integer", "The uid from mail_list.")}, required: []string{"uid"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				uid, _ := argInt(a, "uid")
				f := argStr(a, "folder")
				if f == "" {
					f = "Inbox"
				}
				if err := s.mbx.Archive(ctx, c.OrgID, c.AgentID, f, uint32(uid)); err != nil {
					return "", err
				}
				return "Archived.", nil
			}},
	}
}
