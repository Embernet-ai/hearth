package api

// More kinds for archive, restore and list_archived: the things a person removes in
// settings (a space, a team, a webhook, a rule, a view, a custom field, a canvas box or line,
// a downtime entry, a checklist line, a favorite). Each kind is registered by whatever owns
// it, with the owner's own archive and restore calls, so the permission check, the audit row
// and the cascade are the page's. Nothing here deletes anything.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/agents"
)

// ArchivedItem is one archived record in a listing.
type ArchivedItem struct {
	ID    string
	Name  string
	Extra string
	At    time.Time
}

// ArchiveKind is one more kind the archive, restore and list_archived tools take.
type ArchiveKind struct {
	// Name is the type argument, such as "team".
	Name string
	// About is the line in the tool descriptions: what it is, what else it needs, what comes back.
	About string
	// Archive and Restore act with the caller's own rights and return the owner's errors. A
	// refusal for rights is a userError; a missing or wrong-state record is ErrNotFound.
	Archive func(ctx context.Context, c *agents.Caller, id string, a map[string]any) error
	Restore func(ctx context.Context, c *agents.Caller, id string, a map[string]any) error
	// List reads what the caller could restore.
	List func(ctx context.Context, c *agents.Caller, a map[string]any, limit int) ([]ArchivedItem, error)
}

// AdminChecker answers whether somebody is an owner or super admin.
type AdminChecker interface {
	IsAdmin(ctx context.Context, orgID, principalID string) (bool, error)
}

// WithAdmin lets the kinds that only an admin may remove check it.
func (s *Service) WithAdmin(a AdminChecker) *Service {
	s.admin = a
	return s
}

// RequireAdmin refuses a caller who is not an owner or super admin, in words an assistant can act on.
func (s *Service) RequireAdmin(ctx context.Context, c *agents.Caller, what string) error {
	if c.Subjects.Super() {
		return nil
	}
	if s.admin != nil {
		if ok, err := s.admin.IsAdmin(ctx, c.OrgID, c.Subjects.Principal()); err != nil {
			return err
		} else if ok {
			return nil
		}
	}
	return userError("only an owner or a super admin may " + what)
}

// WithArchive registers one more archivable kind.
func (s *Service) WithArchive(k ArchiveKind) *Service {
	if s.archiveKinds == nil {
		s.archiveKinds = map[string]ArchiveKind{}
	}
	s.archiveKinds[k.Name] = k
	return s
}

func (s *Service) extraArchiveNames() []string {
	names := make([]string, 0, len(s.archiveKinds))
	for n := range s.archiveKinds {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func (s *Service) extraArchiveTypes() string {
	names := make([]string, 0, len(s.archiveKinds))
	for n := range s.archiveKinds {
		names = append(names, n)
	}
	sort.Strings(names)
	var parts []string
	for _, n := range names {
		parts = append(parts, n+" ("+s.archiveKinds[n].About+")")
	}
	return strings.Join(parts, ", ")
}

func (s *Service) archiveExtra(ctx context.Context, c *agents.Caller, a map[string]any, typ, id string, doArchive bool) (string, bool, error) {
	k, ok := s.archiveKinds[typ]
	if !ok {
		return "", false, nil
	}
	f, done := k.Archive, "Archived"
	if !doArchive {
		f, done = k.Restore, "Restored"
	}
	if err := f(ctx, c, id, a); err != nil {
		return "", true, err
	}
	msg := fmt.Sprintf("%s %s %s.", done, typ, id)
	if doArchive {
		msg += fmt.Sprintf(" It is archived, not lost: restore with type %s and id %s.", typ, id)
	}
	return msg, true, nil
}

func (s *Service) listExtra(ctx context.Context, c *agents.Caller, a map[string]any, typ string, limit int) (string, bool, error) {
	k, ok := s.archiveKinds[typ]
	if !ok {
		return "", false, nil
	}
	rows, err := k.List(ctx, c, a, limit)
	if err != nil {
		return "", true, err
	}
	if len(rows) == 0 {
		return "Nothing is archived that you could restore.", true, nil
	}
	var b strings.Builder
	for i, r := range rows {
		if i >= limit {
			break
		}
		when := ""
		if !r.At.IsZero() {
			when = " " + r.At.Format("2006-01-02 15:04")
		}
		fmt.Fprintf(&b, "- %s id=%s%s%s\n", r.Name, r.ID, r.Extra, when)
	}
	return b.String(), true, nil
}

// Refuse is an error whose text goes to the assistant as it is, for a refusal the owner of a kind words itself.
func Refuse(msg string) error { return userError(msg) }

// ArchiveKinds names the settings kinds registered with WithArchive, for a page that lists them.
func (s *Service) ArchiveKinds() []string { return s.extraArchiveNames() }

// ArchiveList lists one registered kind's archived records the caller could restore. args carries what the kind needs to look (a
// custom field's kind, a canvas id, a document id). A kind that is not registered answers nothing.
func (s *Service) ArchiveList(ctx context.Context, c *agents.Caller, kind string, args map[string]any, limit int) ([]ArchivedItem, error) {
	k, ok := s.archiveKinds[kind]
	if !ok {
		return nil, nil
	}
	return k.List(ctx, c, args, limit)
}

// ArchiveRestore restores one record of a registered kind with the caller's own rights. ok is false for a kind that is not registered.
func (s *Service) ArchiveRestore(ctx context.Context, c *agents.Caller, kind, id string, args map[string]any) (ok bool, err error) {
	k, found := s.archiveKinds[kind]
	if !found {
		return false, nil
	}
	return true, k.Restore(ctx, c, id, args)
}
