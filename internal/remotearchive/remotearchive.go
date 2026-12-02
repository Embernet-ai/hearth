// Package remotearchive archives and restores the things Hearth shows from other apps:
// forms, marketing emails, campaigns and segments, and social posts.
//
// Those apps only know how to delete for good. Hearth never calls that. Archiving pauses
// or unpublishes the item where it lives and writes down what state it was in, with who
// and when; restoring puts back exactly that state, not a guess. The archive rows are
// also how the lists know to hide an archived item.
package remotearchive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/forms"
	"github.com/Embernet-ai/hearth/internal/mautic"
	"github.com/Embernet-ai/hearth/internal/social"
)

var (
	// ErrNotFound covers an item that is missing, not archived (for a restore) or already archived (for an archive).
	ErrNotFound = errors.New("remotearchive: not found in that state")
	// ErrUnsupported is a request this cannot do without losing something, said in words.
	ErrUnsupported = errors.New("remotearchive: not supported")
	// ErrOff is a provider this installation does not have.
	ErrOff = errors.New("remotearchive: that app is not set up on this installation")
)

// Kinds.
const (
	KindForm     = "form"
	KindEmail    = "email"
	KindCampaign = "campaign"
	KindSegment  = "segment"
	KindContact  = "contact"
	KindPost     = "post"
)

// FormsAPI is the part of the forms client this uses.
type FormsAPI interface {
	Enabled() bool
	Get(ctx context.Context, id string) (*forms.Form, error)
	SetStatus(ctx context.Context, id string, s forms.Status) error
	Schedule(ctx context.Context, id string, publishDate, closeDate string) error
}

// SocialAPI is the part of the social client this uses.
type SocialAPI interface {
	Enabled() bool
	Posts(ctx context.Context, from, to time.Time) ([]social.Post, error)
	SetStatus(ctx context.Context, id, status string) error
}

// MarketingAPI is the part of the marketing client this uses.
type MarketingAPI interface {
	GetEmail(ctx context.Context, id int64) (*mautic.Email, error)
	SetEmailPublished(ctx context.Context, id int64, on bool) error
	Campaigns(ctx context.Context, search string, limit, start int) ([]mautic.Campaign, int, error)
	SetCampaignPublished(ctx context.Context, id int64, on bool) error
	SegmentList(ctx context.Context) ([]mautic.Segment, error)
	SaveSegment(ctx context.Context, id int64, name, alias, description string, published bool) (int64, error)
	GetContact(ctx context.Context, id int64) (*mautic.Contact, error)
	SaveContact(ctx context.Context, id int64, in mautic.ContactInput) (int64, error)
	SetDoNotEmail(ctx context.Context, id int64, on bool, comment string) error
	ContactSegments(ctx context.Context, contactID int64) ([]int64, error)
	SegmentAdd(ctx context.Context, segmentID, contactID int64) error
	SegmentRemove(ctx context.Context, segmentID, contactID int64) error
}

// Service archives and restores.
type Service struct {
	db        *pgxpool.Pool
	Forms     FormsAPI
	Social    SocialAPI
	Marketing MarketingAPI
}

// New builds it. Any provider may be nil: that app is not set up.
func New(db *pgxpool.Pool) *Service { return &Service{db: db} }

// Row is one archived item.
type Row struct {
	Kind, RemoteID, Name string
	ArchivedAt           time.Time
	// By is who archived it.
	By string
}

type prior struct {
	Status    string `json:"status,omitempty"`
	PublishOn string `json:"publishOn,omitempty"`
	CloseOn   string `json:"closeOn,omitempty"`
	Published *bool  `json:"published,omitempty"`
	Alias     string `json:"alias,omitempty"`
	// A marketing contact: what it held when archived.
	DNC      bool     `json:"dnc,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Segments []int64  `json:"segments,omitempty"`
	Desc     string   `json:"description,omitempty"`
}

func providerOf(kind string) string {
	switch kind {
	case KindForm:
		return "forms"
	case KindPost:
		return "social"
	}
	return "marketing"
}

func intID(id string) (int64, error) {
	var n int64
	if _, err := fmt.Sscan(id, &n); err != nil || n <= 0 {
		return 0, fmt.Errorf("%w: %q is not an id", ErrNotFound, id)
	}
	return n, nil
}

// Archive pauses or unpublishes the item where it lives, records what it was, and returns its name. An item that is
// already archived answers ErrNotFound.
func (s *Service) Archive(ctx context.Context, orgID, actorID, kind, id string) (string, error) {
	if live, err := s.isArchived(ctx, orgID, kind, id); err != nil {
		return "", err
	} else if live {
		return "", ErrNotFound
	}
	var name string
	var p prior
	switch kind {
	case KindForm:
		if s.Forms == nil || !s.Forms.Enabled() {
			return "", ErrOff
		}
		f, err := s.Forms.Get(ctx, id)
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrNotFound, err)
		}
		name, p = f.Name, prior{Status: string(f.Status), PublishOn: f.PublishOn, CloseOn: f.CloseOn}
		if f.Status != forms.Paused {
			if err := s.Forms.SetStatus(ctx, id, forms.Paused); err != nil {
				return "", err
			}
		}
	case KindPost:
		if s.Social == nil || !s.Social.Enabled() {
			return "", ErrOff
		}
		post, err := s.findPost(ctx, id)
		if err != nil {
			return "", err
		}
		if post.State == "PUBLISHED" {
			return "", fmt.Errorf("%w: a published post is already out on its channel, and taking it back would mean removing it there", ErrUnsupported)
		}
		name, p = post.Content, prior{Status: post.State}
		if len(name) > 80 {
			name = name[:80]
		}
		if post.State == "QUEUE" {
			if err := s.Social.SetStatus(ctx, id, "draft"); err != nil {
				return "", err
			}
		}
	case KindContact:
		if s.Marketing == nil {
			return "", ErrOff
		}
		n, err := intID(id)
		if err != nil {
			return "", err
		}
		ct, err := s.Marketing.GetContact(ctx, n)
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrNotFound, err)
		}
		segs, err := s.Marketing.ContactSegments(ctx, n)
		if err != nil {
			return "", err
		}
		name, p = ct.Name(), prior{DNC: ct.DoNotEmail, Tags: ct.Tags, Segments: segs}
		// Marked do not contact, tagged archived and out of every segment. What it was is written down first.
		if !ct.DoNotEmail {
			if err := s.Marketing.SetDoNotEmail(ctx, n, true, mautic.ArchiveComment); err != nil {
				return "", err
			}
		}
		if _, err := s.Marketing.SaveContact(ctx, n, mautic.ContactInput{First: ct.First, Last: ct.Last, Email: ct.Email, Company: ct.Company, Tags: append(append([]string{}, ct.Tags...), "archived")}); err != nil {
			return "", err
		}
		for _, sg := range segs {
			if err := s.Marketing.SegmentRemove(ctx, sg, n); err != nil {
				return "", err
			}
		}
	case KindEmail, KindCampaign, KindSegment:
		if s.Marketing == nil {
			return "", ErrOff
		}
		n, err := intID(id)
		if err != nil {
			return "", err
		}
		var pub bool
		switch kind {
		case KindEmail:
			e, err := s.Marketing.GetEmail(ctx, n)
			if err != nil {
				return "", fmt.Errorf("%w: %v", ErrNotFound, err)
			}
			name, pub = e.Name, e.Published
			if pub {
				if err := s.Marketing.SetEmailPublished(ctx, n, false); err != nil {
					return "", err
				}
			}
		case KindCampaign:
			c, err := s.findCampaign(ctx, n)
			if err != nil {
				return "", err
			}
			name, pub = c.Name, c.Published
			if pub {
				if err := s.Marketing.SetCampaignPublished(ctx, n, false); err != nil {
					return "", err
				}
			}
		case KindSegment:
			seg, err := s.findSegment(ctx, n)
			if err != nil {
				return "", err
			}
			name, pub = seg.Name, seg.Published
			p.Alias, p.Desc = seg.Alias, seg.Description
			if pub {
				if _, err := s.Marketing.SaveSegment(ctx, n, seg.Name, seg.Alias, seg.Description, false); err != nil {
					return "", err
				}
			}
		}
		p.Published = &pub
	default:
		return "", fmt.Errorf("%w: kind %q", ErrUnsupported, kind)
	}
	raw, _ := json.Marshal(p)
	if _, err := s.db.Exec(ctx, `INSERT INTO remote_archives (org_id, provider, kind, remote_id, name, prior, archived_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, orgID, providerOf(kind), kind, id, name, raw, actorID); err != nil {
		return "", fmt.Errorf("remotearchive: record: %w", err)
	}
	return name, nil
}

// Restore puts the item back exactly as it was when it was archived.
func (s *Service) Restore(ctx context.Context, orgID, actorID, kind, id string) error {
	var raw []byte
	var rowID string
	err := s.db.QueryRow(ctx, `SELECT id::text, prior FROM remote_archives
		WHERE org_id=$1 AND provider=$2 AND kind=$3 AND remote_id=$4 AND restored_at IS NULL`, orgID, providerOf(kind), kind, id).Scan(&rowID, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("remotearchive: read: %w", err)
	}
	var p prior
	_ = json.Unmarshal(raw, &p)
	switch kind {
	case KindForm:
		if s.Forms == nil || !s.Forms.Enabled() {
			return ErrOff
		}
		st := forms.Status(p.Status)
		if st == forms.Scheduled {
			// A scheduled form is a draft with its dates; the dates put it back on the schedule.
			if err := s.Forms.SetStatus(ctx, id, forms.Draft); err != nil {
				return err
			}
			if err := s.Forms.Schedule(ctx, id, p.PublishOn, p.CloseOn); err != nil {
				return err
			}
		} else if st != forms.Paused {
			if err := s.Forms.SetStatus(ctx, id, st); err != nil {
				return err
			}
		}
	case KindPost:
		if s.Social == nil || !s.Social.Enabled() {
			return ErrOff
		}
		if p.Status == "QUEUE" {
			if err := s.Social.SetStatus(ctx, id, "schedule"); err != nil {
				return err
			}
		}
	case KindContact:
		if s.Marketing == nil {
			return ErrOff
		}
		n, err := intID(id)
		if err != nil {
			return err
		}
		ct, err := s.Marketing.GetContact(ctx, n)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrNotFound, err)
		}
		if !p.DNC {
			if err := s.Marketing.SetDoNotEmail(ctx, n, false, ""); err != nil {
				return err
			}
		}
		// The tags it had, and the archived tag taken off (a leading minus removes a tag in Mautic).
		if _, err := s.Marketing.SaveContact(ctx, n, mautic.ContactInput{First: ct.First, Last: ct.Last, Email: ct.Email, Company: ct.Company, Tags: append(append([]string{}, p.Tags...), "-archived")}); err != nil {
			return err
		}
		for _, sg := range p.Segments {
			if err := s.Marketing.SegmentAdd(ctx, sg, n); err != nil {
				return err
			}
		}
	case KindEmail, KindCampaign, KindSegment:
		if s.Marketing == nil {
			return ErrOff
		}
		n, err := intID(id)
		if err != nil {
			return err
		}
		on := p.Published != nil && *p.Published
		if on {
			switch kind {
			case KindEmail:
				err = s.Marketing.SetEmailPublished(ctx, n, true)
			case KindCampaign:
				err = s.Marketing.SetCampaignPublished(ctx, n, true)
			case KindSegment:
				var seg *mautic.Segment
				if seg, err = s.findSegment(ctx, n); err == nil {
					_, err = s.Marketing.SaveSegment(ctx, n, seg.Name, p.Alias, seg.Description, true)
				}
			}
			if err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("%w: kind %q", ErrUnsupported, kind)
	}
	_, err = s.db.Exec(ctx, `UPDATE remote_archives SET restored_by=$2, restored_at=now() WHERE id=$1`, rowID, actorID)
	return err
}

func (s *Service) isArchived(ctx context.Context, orgID, kind, id string) (bool, error) {
	var n int
	err := s.db.QueryRow(ctx, `SELECT count(*) FROM remote_archives WHERE org_id=$1 AND provider=$2 AND kind=$3 AND remote_id=$4 AND restored_at IS NULL`,
		orgID, providerOf(kind), kind, id).Scan(&n)
	return n > 0, err
}

// Hidden is the ids of one kind that are archived, for a list to leave out.
func (s *Service) Hidden(ctx context.Context, orgID, kind string) map[string]bool {
	out := map[string]bool{}
	if s == nil {
		return out
	}
	rows, err := s.db.Query(ctx, `SELECT remote_id FROM remote_archives WHERE org_id=$1 AND provider=$2 AND kind=$3 AND restored_at IS NULL`, orgID, providerOf(kind), kind)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out
}

// List is what is archived of one kind, newest first.
func (s *Service) List(ctx context.Context, orgID, kind string, limit int) ([]Row, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := s.db.Query(ctx, `SELECT r.kind, r.remote_id, r.name, r.archived_at, COALESCE(NULLIF(p.display_name,''), '')
		FROM remote_archives r LEFT JOIN principals p ON p.id = r.archived_by
		WHERE r.org_id=$1 AND r.provider=$2 AND r.kind=$3 AND r.restored_at IS NULL ORDER BY r.archived_at DESC LIMIT $4`, orgID, providerOf(kind), kind, limit)
	if err != nil {
		return nil, fmt.Errorf("remotearchive: list: %w", err)
	}
	defer rows.Close()
	var out []Row
	for rows.Next() {
		var r Row
		if err := rows.Scan(&r.Kind, &r.RemoteID, &r.Name, &r.ArchivedAt, &r.By); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) findPost(ctx context.Context, id string) (*social.Post, error) {
	posts, err := s.Social.Posts(ctx, time.Now().AddDate(-1, 0, 0), time.Now().AddDate(1, 0, 0))
	if err != nil {
		return nil, err
	}
	for i := range posts {
		if posts[i].ID == id {
			return &posts[i], nil
		}
	}
	return nil, ErrNotFound
}

func (s *Service) findCampaign(ctx context.Context, id int64) (*mautic.Campaign, error) {
	rows, _, err := s.Marketing.Campaigns(ctx, "", 500, 0)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if rows[i].ID == id {
			return &rows[i], nil
		}
	}
	return nil, ErrNotFound
}

func (s *Service) findSegment(ctx context.Context, id int64) (*mautic.Segment, error) {
	rows, err := s.Marketing.SegmentList(ctx)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if rows[i].ID == id {
			return &rows[i], nil
		}
	}
	return nil, ErrNotFound
}
