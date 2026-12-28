package channels

// Direct messages: one-to-one and small-group conversations between people in the company. A direct message is a channel of kind dm
// whose members are exactly its participants. It is private to them: it never appears in anybody else's list, is never readable or
// searchable or joinable by anybody else, and its files are theirs. Opening a conversation with the same set of people finds the
// conversation that already exists, so there is never a duplicate.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/core"
)

// MaxDMPeople is the most people in one direct message, the person who starts it included.
const MaxDMPeople = 8

var (
	ErrDMPeople = errors.New("channels: a direct message is between 2 and 8 people")
)

func dmKey(ids []string) string {
	sorted := append([]string(nil), ids...)
	sort.Strings(sorted)
	h := sha256.Sum256([]byte(strings.Join(sorted, ",")))
	return hex.EncodeToString(h[:])
}

// OpenDM returns the direct message between the person and the others, making it the first time. created reports whether it was made.
func (s *Service) OpenDM(ctx context.Context, orgID string, actor core.Subjects, others []string) (ch *Channel, created bool, err error) {
	me := actor.Principal()
	if me == "" {
		return nil, false, errors.New("channels: no acting principal")
	}
	set := map[string]bool{me: true}
	for _, o := range others {
		if _, perr := uuid.Parse(o); perr != nil {
			return nil, false, ErrNotFound
		}
		set[o] = true
	}
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	if len(ids) < 2 || len(ids) > MaxDMPeople {
		return nil, false, ErrDMPeople
	}

	// Everyone has to be an active person here. A contractor can message only the people it may be shown, the same rule a mention
	// follows, so a direct message is not a way to find out who else is in the company.
	var ok int
	if err := s.db.QueryRow(ctx, `
		WITH RECURSIVE `+core.ReachablePeople("$3", "$4")+`
		SELECT count(*) FROM principals
		 WHERE org_id = $1 AND id = ANY($2::uuid[]) AND status = 'active' AND kind = 'user'
		   AND ($5::boolean
		        OR NOT EXISTS (SELECT 1 FROM principals a WHERE a.id = $3::uuid AND (a.contractor OR a.reviewer))
		        OR id = $3::uuid OR id IN (SELECT id FROM reachable_people))`,
		orgID, ids, me, actor.Keys(), actor.Super()).Scan(&ok); err != nil {
		return nil, false, fmt.Errorf("channels: check people: %w", err)
	}
	if ok != len(ids) {
		return nil, false, ErrNotFound
	}

	key := dmKey(ids)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("channels: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id string
	switch qerr := tx.QueryRow(ctx, `SELECT id::text FROM channels WHERE org_id = $1 AND dm_key = $2`, orgID, key).Scan(&id); {
	case qerr == nil:
		// Reopened: the person is put back if they had left it, and it is brought out of the archive if somebody archived it.
		if _, err := tx.Exec(ctx, `INSERT INTO channel_members (channel_id, principal_id, role, last_read_at) VALUES ($1,$2,'member', now()) ON CONFLICT DO NOTHING`, id, me); err != nil {
			return nil, false, fmt.Errorf("channels: rejoin: %w", err)
		}
	case errors.Is(qerr, pgx.ErrNoRows):
		id = uuid.NewString()
		slug := "dm-" + key[:20]
		if _, err := tx.Exec(ctx, `
			INSERT INTO channels (id, org_id, slug, name, topic, visibility, created_by, kind, dm_key)
			VALUES ($1,$2,$3,'Direct message','','private',$4,'dm',$5)`, id, orgID, slug, me, key); err != nil {
			return nil, false, fmt.Errorf("channels: create direct message: %w", err)
		}
		for _, p := range ids {
			if _, err := tx.Exec(ctx, `INSERT INTO channel_members (channel_id, principal_id, role, last_read_at) VALUES ($1,$2,'member', now())`, id, p); err != nil {
				return nil, false, fmt.Errorf("channels: add participant: %w", err)
			}
		}
		created = true
	default:
		return nil, false, fmt.Errorf("channels: find direct message: %w", qerr)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, false, fmt.Errorf("channels: commit: %w", err)
	}
	ch, err = s.Get(ctx, orgID, me, id)
	return ch, created, err
}
