package mail

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	gomail "github.com/emersion/go-message/mail"
)

// ForwardedHeader marks a message Hearth has resent. The value is the address that resent it, so a message that comes back to the same address is a loop.
const ForwardedHeader = "X-Hearth-Forwarded"

// ErrLoop is a message this address has already forwarded once: resending it again would send it round forever.
var ErrLoop = errors.New("this address already forwarded that message")

// Raw reads one message's bytes without marking it seen.
func (s Server) Raw(user, pass, folder string, uid uint32) ([]byte, error) {
	var raw []byte
	err := s.session(user, pass, func(c *imapclient.Client) error {
		if _, err := c.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
			return ErrNoFolder
		}
		sec := &imap.FetchItemBodySection{Peek: true}
		msgs, err := c.Fetch(imap.UIDSetNum(imap.UID(uid)), &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{sec}}).Collect()
		if err != nil {
			return err
		}
		if len(msgs) == 0 {
			return ErrNoMessage
		}
		raw = msgs[0].FindBodySection(sec)
		return nil
	})
	return raw, err
}

// Forward resends one message in a folder to the addresses in to, then moves it to Archive. The new message is from the mailbox's own address, so
// the receiving server sees a sender that signs and authenticates as the mailbox's domain; the first sender is the Reply-To, so an answer reaches
// them, and the original rides along whole as an attached message, so nothing is lost. A message this address already forwarded is refused with ErrLoop.
func (s Server) Forward(user, pass, folder string, uid uint32, to []string) error {
	raw, err := s.Raw(user, pass, folder, uid)
	if err != nil {
		return err
	}
	o, err := forwardOutgoing(user, raw, to)
	if err != nil {
		return err
	}
	if err := s.Send(user, pass, o); err != nil {
		return err
	}
	return s.Archive(user, pass, folder, uid)
}

// forwardOutgoing builds the message that carries raw to the addresses in to.
func forwardOutgoing(user string, raw []byte, to []string) (Outgoing, error) {
	if len(to) == 0 {
		return Outgoing{}, errors.New("mail: say who it is forwarded to")
	}
	if forwardedBy(raw, user) {
		return Outgoing{}, ErrLoop
	}
	m, err := parse(raw)
	if err != nil {
		return Outgoing{}, fmt.Errorf("mail: cannot read the message to forward: %w", err)
	}
	var b strings.Builder
	b.WriteString("Forwarded from " + user + ".\r\n")
	if m.From != "" {
		b.WriteString("From: " + m.From + "\r\n")
	}
	if len(m.To) > 0 {
		b.WriteString("To: " + strings.Join(m.To, ", ") + "\r\n")
	}
	if !m.Date.IsZero() {
		b.WriteString("Date: " + m.Date.Format("Mon, 02 Jan 2006 15:04:05 -0700") + "\r\n")
	}
	b.WriteString("Subject: " + m.Subject + "\r\n\r\n")
	b.WriteString(m.Text)
	o := Outgoing{
		To:          to,
		Subject:     "Fwd: " + strings.TrimPrefix(m.Subject, "Fwd: "),
		Body:        b.String(),
		Attachments: []Attachment{{Name: "original.eml", ContentType: "message/rfc822", Data: raw}},
		Headers:     map[string]string{ForwardedHeader: user},
	}
	if a, err := gomail.ParseAddress(m.From); err == nil {
		o.ReplyTo = a.String()
	}
	return o, nil
}

// forwardedBy reports whether the header block of raw carries ForwardedHeader with this address.
func forwardedBy(raw []byte, user string) bool {
	head := raw
	if i := bytes.Index(raw, []byte("\r\n\r\n")); i >= 0 {
		head = raw[:i]
	} else if i := bytes.Index(raw, []byte("\n\n")); i >= 0 {
		head = raw[:i]
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(head), "\r\n", "\n"), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), ForwardedHeader) && strings.EqualFold(strings.TrimSpace(v), user) {
			return true
		}
	}
	return false
}
