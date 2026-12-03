package api

// The block list as tools: list who nobody contacts, add a person or a company, take one off, and ask whether an address is
// on it. An admin's token changes the list; the service checks that, so the tool and the Settings page answer the same.

import (
	"context"
	"fmt"
	"strings"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/blocklist"
)

// BlockStore is the block list as the tools use it.
type BlockStore interface {
	List(ctx context.Context, orgID string, withRemoved bool) ([]blocklist.Entry, error)
	Add(ctx context.Context, orgID, actor string, in blocklist.Input) (*blocklist.Entry, error)
	Remove(ctx context.Context, orgID, actor, id string) error
	CheckEmails(ctx context.Context, orgID string, addrs ...string) error
}

// WithBlocklist switches the block list tools on. Nil leaves them off.
func (s *Service) WithBlocklist(b BlockStore) *Service { s.blocks = b; return s }

func entryLine(e blocklist.Entry) string {
	by := e.AddedByName
	if by == "" {
		by = "an admin"
	}
	line := fmt.Sprintf("- %s: %s, added by %s on %s", e.Kind, e.Covers(), by, e.AddedAt.Format("2006-01-02"))
	if e.Reason != "" {
		line += " (" + e.Reason + ")"
	}
	return line + " id=" + e.ID
}

func (s *Service) blocklistTools() []appTool {
	return []appTool{
		{name: "blocklist_list", desc: "The block list: the people and companies nobody contacts. Every email, campaign and send in Hearth refuses them.",
			props: map[string]any{"removed": p("boolean", "Optional. Also list the entries that were taken off.")},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				list, err := s.blocks.List(ctx, c.OrgID, a["removed"] == true)
				if err != nil {
					return "", err
				}
				if len(list) == 0 {
					return "Nobody is on the block list.", nil
				}
				var b strings.Builder
				for _, e := range list {
					b.WriteString(entryLine(e))
					if !e.Active() {
						b.WriteString(" [removed " + e.RemovedAt.Format("2006-01-02") + " by " + e.RemovedByName + "]")
					}
					b.WriteString("\n")
				}
				return b.String(), nil
			}},
		{name: "blocklist_check", desc: "Whether an email address is on the block list, and who put it there.",
			props:    map[string]any{"email": p("string", "The address.")},
			required: []string{"email"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				if err := s.blocks.CheckEmails(ctx, c.OrgID, argStr(a, "email")); err != nil {
					if blocklist.IsBlocked(err) {
						return err.Error(), nil
					}
					return "", err
				}
				return argStr(a, "email") + " is not on the block list.", nil
			}},
		{name: "blocklist_add", write: true, desc: "Put a person (name and email address) or a company (name and email domain) on the block list. Every contact, company and address that matches it is blocked, the ones made later too, and every way Hearth contacts somebody refuses them. An admin only.",
			props: map[string]any{"kind": p("string", "person or company."), "name": p("string", "The person's or the company's name."),
				"email": p("string", "A person's email address."), "domain": p("string", "A company's email domain, like example.com."), "reason": p("string", "Why. Shown with the block.")},
			required: []string{"kind", "name"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				e, err := s.blocks.Add(ctx, c.OrgID, c.AgentID, blocklist.Input{Kind: blocklist.Kind(argStr(a, "kind")), Name: argStr(a, "name"),
					Email: argStr(a, "email"), Domain: argStr(a, "domain"), Reason: argStr(a, "reason")})
				if err != nil {
					return "", err
				}
				return "Blocked. " + entryLine(*e), nil
			}},
		{name: "blocklist_remove", write: true, desc: "Take an entry off the block list. The entry stays in the history with who removed it, and the removal is audited. An admin only.",
			props:    map[string]any{"id": p("string", "The entry id, from blocklist_list.")},
			required: []string{"id"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				if err := s.blocks.Remove(ctx, c.OrgID, c.AgentID, argStr(a, "id")); err != nil {
					return "", err
				}
				return "Taken off the block list.", nil
			}},
	}
}
