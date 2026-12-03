package mautic

import (
	"context"
	"fmt"
	"strings"

	"github.com/Embernet-ai/hearth/internal/blocklist"
)

// Blocks is the block list as the marketing app's calls use it. It is every active entry in the installation, because
// there is one Mautic for all of it.
type Blocks interface {
	ActiveAll(ctx context.Context) ([]blocklist.Entry, error)
}

// SetBlocks puts the block list in front of every send. With none set nothing is checked.
func (c *Client) SetBlocks(b Blocks) { c.blocks = b }

// BlockComment starts the comment on the do-not-contact Hearth puts on a Mautic contact the block list covers, so the sync can
// tell it from the person's own opt-out and take it off again when the entry is removed.
const BlockComment = "Hearth blocked"

// BlockNote is the comment on the do-not-contact for an entry.
func BlockNote(e blocklist.Entry) string {
	n := BlockComment + ": " + e.Covers()
	if e.AddedByName != "" {
		n += ", added by " + e.AddedByName
	}
	if e.Reason != "" {
		n += " (" + e.Reason + ")"
	}
	return n
}

func (ct Contact) target() blocklist.Target {
	return blocklist.Target{Name: ct.Name(), Emails: []string{ct.Email}, Company: ct.Company}
}

// blockedEntry is the entry covering a Mautic contact, or nil.
func blockedEntry(entries []blocklist.Entry, ct Contact) *blocklist.Entry {
	return blocklist.First(entries, ct.target())
}

// mark puts do not contact on a contact the list covers, unless it already has it.
func (c *Client) mark(ctx context.Context, ct Contact, e blocklist.Entry) error {
	if ct.DoNotEmail {
		return nil
	}
	return c.AddDoNotContact(ctx, ct.ID, DNCManual, BlockNote(e))
}

// SweepBlocked puts do not contact on every Mautic contact the block list covers, so no email, campaign or segment send reaches
// them. It finds them by address, by domain and by company, in Mautic's own search, and checks each one again against the
// entry before it marks it. It returns how many it marked.
func (c *Client) SweepBlocked(ctx context.Context) (int, error) {
	if c.blocks == nil {
		return 0, nil
	}
	entries, err := c.blocks.ActiveAll(ctx)
	if err != nil {
		return 0, fmt.Errorf("mautic: read the block list: %w", err)
	}
	marked := 0
	done := map[int64]bool{}
	for _, e := range entries {
		for _, q := range searchesFor(e) {
			for start := 0; start < 5000; start += 200 {
				list, total, err := c.Contacts(ctx, q, 200, start)
				if err != nil {
					return marked, err
				}
				for _, ct := range list {
					if done[ct.ID] || !e.Matches(ct.target()) {
						continue
					}
					done[ct.ID] = true
					if ct.DoNotEmail {
						continue
					}
					if err := c.mark(ctx, ct, e); err != nil {
						return marked, err
					}
					marked++
				}
				if start+200 >= total {
					break
				}
			}
		}
	}
	return marked, nil
}

func searchesFor(e blocklist.Entry) []string {
	var qs []string
	switch e.Kind {
	case blocklist.Person:
		qs = append(qs, "email:"+e.Email)
	case blocklist.Company:
		if d := blocklist.NormalizeDomain(e.Domain); d != "" {
			qs = append(qs, "email:*@"+d, "email:*."+d)
		}
		if e.Name != "" {
			// Wild at both ends, so "TS Controls" finds "TS Controls, Inc."; the entry checks each one again.
			qs = append(qs, "company:*"+strings.ReplaceAll(e.Name, ":", " ")+"*")
		}
	}
	return qs
}

// RefuseIfBlocked reads the contact and refuses with a *blocklist.BlockedError when the list covers it, marking it do not contact
// on the way, so the refusal holds if somebody sends from Mautic itself.
func (c *Client) refuseIfBlocked(ctx context.Context, contactID int64) error {
	if c.blocks == nil {
		return nil
	}
	entries, err := c.blocks.ActiveAll(ctx)
	if err != nil {
		return fmt.Errorf("mautic: read the block list: %w", err)
	}
	if len(entries) == 0 {
		return nil
	}
	ct, err := c.GetContact(ctx, contactID)
	if err != nil {
		return err
	}
	e := blockedEntry(entries, *ct)
	if e == nil {
		return nil
	}
	if err := c.mark(ctx, *ct, *e); err != nil {
		return err
	}
	who := ct.Email
	if who == "" {
		who = ct.Name()
	}
	return &blocklist.BlockedError{Entry: *e, Who: who}
}

// RefuseAddress refuses an address that is on the block list.
func (c *Client) RefuseAddress(ctx context.Context, addr string) error {
	if c.blocks == nil {
		return nil
	}
	entries, err := c.blocks.ActiveAll(ctx)
	if err != nil {
		return fmt.Errorf("mautic: read the block list: %w", err)
	}
	if e := blocklist.First(entries, blocklist.Target{Emails: []string{addr}}); e != nil {
		return &blocklist.BlockedError{Entry: *e, Who: blocklist.NormalizeEmail(addr)}
	}
	return nil
}
