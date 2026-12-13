package workspace

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Retention scopes: the three places Hearth keeps what people wrote and uploaded.
const (
	ScopeMessages  = "messages"
	ScopeFiles     = "files"
	ScopeDocuments = "documents"
)

// Scopes lists them in the order the page shows them.
var Scopes = []string{ScopeMessages, ScopeFiles, ScopeDocuments}

// Policy archives what is older than Days in one scope.
type Policy struct {
	ID        string
	Scope     string
	Days      int
	Enabled   bool
	UpdatedAt time.Time
}

// Hold keeps the content of its custodians out of every retention sweep. No custodians means everybody.
type Hold struct {
	ID             string
	Name           string
	Matter         string
	Custodians     []string
	CustodianNames []string
	From, To       *time.Time
	CreatedBy      string
	CreatedAt      time.Time
	ReleasedAt     *time.Time
	ReleasedBy     string
}

// Active reports whether the hold still protects.
func (h Hold) Active() bool { return h.ReleasedAt == nil }

// Policies returns the organisation's policies.
func (s *Service) Policies(ctx context.Context, orgID string) ([]Policy, error) {
	rows, err := s.db.Query(ctx, `SELECT id::text, scope, days, enabled, updated_at FROM retention_policies
		WHERE org_id=$1 AND archived_at IS NULL ORDER BY scope`, orgID)
	if err != nil {
		return nil, fmt.Errorf("workspace: read policies: %w", err)
	}
	defer rows.Close()
	var out []Policy
	for rows.Next() {
		var p Policy
		if err := rows.Scan(&p.ID, &p.Scope, &p.Days, &p.Enabled, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func validScope(scope string) bool {
	for _, s := range Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// SetPolicy makes or changes the policy for a scope. An admin only.
func (s *Service) SetPolicy(ctx context.Context, orgID, actor, scope string, days int, enabled bool) (*Policy, error) {
	if err := s.admin(ctx, orgID, actor); err != nil {
		return nil, err
	}
	if !validScope(scope) {
		return nil, invalid("choose messages, files or documents")
	}
	if days < 1 || days > 36500 {
		return nil, invalid("days is between 1 and 36500")
	}
	var p Policy
	err := s.tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE retention_policies SET days=$3, enabled=$4, updated_at=now()
			WHERE org_id=$1 AND scope=$2 AND archived_at IS NULL RETURNING id::text, scope, days, enabled, updated_at`,
			orgID, scope, days, enabled).Scan(&p.ID, &p.Scope, &p.Days, &p.Enabled, &p.UpdatedAt)
		if err == pgx.ErrNoRows {
			err = tx.QueryRow(ctx, `INSERT INTO retention_policies (id, org_id, scope, days, enabled, created_by)
				VALUES ($1,$2,$3,$4,$5,$6) RETURNING id::text, scope, days, enabled, updated_at`,
				uuid.NewString(), orgID, scope, days, enabled, actor).Scan(&p.ID, &p.Scope, &p.Days, &p.Enabled, &p.UpdatedAt)
		}
		if err != nil {
			return err
		}
		return record(ctx, tx, orgID, actor, "retention.set", "retention_policy", p.ID, map[string]any{"scope": scope, "days": days, "enabled": enabled})
	})
	if err != nil {
		return nil, fmt.Errorf("workspace: set the policy: %w", err)
	}
	return &p, nil
}

// RemovePolicy archives a policy. What it already archived stays archived until restored.
func (s *Service) RemovePolicy(ctx context.Context, orgID, actor, id string) error {
	if err := s.admin(ctx, orgID, actor); err != nil {
		return err
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE retention_policies SET archived_at=now() WHERE id=$1 AND org_id=$2 AND archived_at IS NULL`, id, orgID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return record(ctx, tx, orgID, actor, "retention.archive", "retention_policy", id, nil)
	})
}

// protectedSQL is true for a row a legal hold covers. alias is the table, author and created are its columns.
func protectedSQL(alias, author, created string) string {
	return `EXISTS (SELECT 1 FROM legal_holds h WHERE h.org_id = ` + alias + `.org_id AND h.released_at IS NULL
		AND (cardinality(h.custodian_ids) = 0 OR ` + alias + `.` + author + ` = ANY(h.custodian_ids))
		AND (h.from_at IS NULL OR ` + alias + `.` + created + ` >= h.from_at)
		AND (h.to_at IS NULL OR ` + alias + `.` + created + ` <= h.to_at))`
}

// scopeSQL says how to archive each scope: the table, its author column, and the statement that finds what is due.
var scopeSQL = map[string]struct{ table, author, created, live string }{
	ScopeMessages:  {"messages", "author_id", "created_at", "m.deleted_at IS NULL"},
	ScopeFiles:     {"files", "uploaded_by", "created_at", "m.deleted_at IS NULL AND m.status = 'ready'"},
	ScopeDocuments: {"documents", "owner_id", "created_at", "m.deleted_at IS NULL AND m.kind IN ('doc', 'note', 'wiki')"},
}

// Sweep archives everything the organisation's enabled policies say is due, except what a legal hold covers. It returns how many
// items it archived per scope. Each one is recorded so Restore can bring it back.
func (s *Service) Sweep(ctx context.Context, orgID string) (map[string]int, error) {
	pols, err := s.Policies(ctx, orgID)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, p := range pols {
		if !p.Enabled {
			continue
		}
		sc := scopeSQL[p.Scope]
		cutoff := time.Now().AddDate(0, 0, -p.Days)
		var n int
		err := s.tx(ctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `UPDATE `+sc.table+` m SET deleted_at = now()
				WHERE m.org_id=$1 AND `+sc.live+` AND m.`+sc.created+` < $2 AND NOT `+protectedSQL("m", sc.author, sc.created)+`
				AND NOT `+inRetainedMatter(p.Scope, "m")+`
				RETURNING m.id::text`, orgID, cutoff)
			if err != nil {
				return err
			}
			var ids []string
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return err
				}
				ids = append(ids, id)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			for _, id := range ids {
				if _, err := tx.Exec(ctx, `INSERT INTO retention_archived (org_id, scope, item_id, policy_id) VALUES ($1,$2,$3,$4)`,
					orgID, p.Scope, id, p.ID); err != nil {
					return err
				}
			}
			n = len(ids)
			if n == 0 {
				return nil
			}
			return record(ctx, tx, orgID, "", "retention.sweep", "retention_policy", p.ID, map[string]any{"scope": p.Scope, "archived": n, "older_than_days": p.Days})
		})
		if err != nil {
			return out, fmt.Errorf("workspace: sweep %s: %w", p.Scope, err)
		}
		out[p.Scope] = n
	}
	// What a matter with its own retention period holds follows that period, not the organisation's.
	if err := s.sweepMatters(ctx, orgID, out); err != nil {
		return out, err
	}
	return out, nil
}

// SweepNow is Sweep for an admin who asked for it. A person who is not an admin is refused.
func (s *Service) SweepNow(ctx context.Context, orgID, actor string) (map[string]int, error) {
	if err := s.admin(ctx, orgID, actor); err != nil {
		return nil, err
	}
	return s.Sweep(ctx, orgID)
}

// SweepAll sweeps every organisation. It is what the daily job runs.
func (s *Service) SweepAll(ctx context.Context) (int, error) {
	rows, err := s.db.Query(ctx, `SELECT org_id::text FROM retention_policies WHERE enabled AND archived_at IS NULL
		UNION SELECT org_id::text FROM matters WHERE retention_days IS NOT NULL`)
	if err != nil {
		return 0, err
	}
	var orgs []string
	for rows.Next() {
		var o string
		if err := rows.Scan(&o); err != nil {
			rows.Close()
			return 0, err
		}
		orgs = append(orgs, o)
	}
	rows.Close()
	total := 0
	var first error
	for _, o := range orgs {
		m, err := s.Sweep(ctx, o)
		if err != nil && first == nil {
			first = err
		}
		for _, n := range m {
			total += n
		}
	}
	return total, first
}

// RestoreSwept brings back everything retention archived in a scope that is still archived. An admin only.
func (s *Service) RestoreSwept(ctx context.Context, orgID, actor, scope string) (int, error) {
	if err := s.admin(ctx, orgID, actor); err != nil {
		return 0, err
	}
	sc, ok := scopeSQL[scope]
	if !ok {
		return 0, invalid("choose messages, files or documents")
	}
	n := 0
	err := s.tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE `+sc.table+` m SET deleted_at = NULL WHERE m.org_id=$1 AND m.id IN
			(SELECT item_id FROM retention_archived WHERE org_id=$1 AND scope=$2 AND restored_at IS NULL)`, orgID, scope)
		if err != nil {
			return err
		}
		n = int(tag.RowsAffected())
		if _, err := tx.Exec(ctx, `UPDATE retention_archived SET restored_at=now(), restored_by=$3 WHERE org_id=$1 AND scope=$2 AND restored_at IS NULL`,
			orgID, scope, actor); err != nil {
			return err
		}
		return record(ctx, tx, orgID, actor, "retention.restore", "retention_policy", "", map[string]any{"scope": scope, "restored": n})
	})
	return n, err
}

// SweptCount is how many items retention has archived in each scope and not yet restored.
func (s *Service) SweptCount(ctx context.Context, orgID string) (map[string]int, error) {
	rows, err := s.db.Query(ctx, `SELECT scope, count(*) FROM retention_archived WHERE org_id=$1 AND restored_at IS NULL GROUP BY scope`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var sc string
		var n int
		if err := rows.Scan(&sc, &n); err != nil {
			return nil, err
		}
		out[sc] = n
	}
	return out, rows.Err()
}

// HoldInput is what an admin fills in to place a hold.
type HoldInput struct {
	Name, Matter string
	Custodians   []string
	From, To     *time.Time
}

// PlaceHold starts a legal hold. An admin only.
func (s *Service) PlaceHold(ctx context.Context, orgID, actor string, in HoldInput) (*Hold, error) {
	if err := s.admin(ctx, orgID, actor); err != nil {
		return nil, err
	}
	in.Name, in.Matter = clean(in.Name), clean(in.Matter)
	if in.Name == "" {
		return nil, invalid("a hold needs a name")
	}
	if in.From != nil && in.To != nil && in.To.Before(*in.From) {
		return nil, invalid("the end date is before the start date")
	}
	cust := in.Custodians
	if cust == nil {
		cust = []string{}
	}
	id := uuid.NewString()
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if len(cust) > 0 {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM principals WHERE org_id=$1 AND id = ANY($2::uuid[])`, orgID, cust).Scan(&n); err != nil {
				return invalid("a custodian is not a person here")
			}
			if n != len(cust) {
				return invalid("a custodian is not a person here")
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO legal_holds (id, org_id, name, matter, custodian_ids, from_at, to_at, created_by)
			VALUES ($1,$2,$3,$4,$5::uuid[],$6,$7,$8)`, id, orgID, in.Name, in.Matter, cust, in.From, in.To, actor); err != nil {
			return err
		}
		return record(ctx, tx, orgID, actor, "legalhold.place", "legal_hold", id, map[string]any{"name": in.Name, "matter": in.Matter, "custodians": cust})
	})
	if err != nil {
		return nil, err
	}
	hs, err := s.Holds(ctx, orgID, true)
	if err != nil {
		return nil, err
	}
	for i := range hs {
		if hs[i].ID == id {
			return &hs[i], nil
		}
	}
	return nil, ErrNotFound
}

// ReleaseHold ends a hold. The row stays, with who released it and when. An admin only.
func (s *Service) ReleaseHold(ctx context.Context, orgID, actor, id string) error {
	if err := s.admin(ctx, orgID, actor); err != nil {
		return err
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE legal_holds SET released_at=now(), released_by=$3 WHERE id=$1 AND org_id=$2 AND released_at IS NULL`, id, orgID, actor)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return record(ctx, tx, orgID, actor, "legalhold.release", "legal_hold", id, nil)
	})
}

// Holds lists the holds, newest first. Released ones come only when asked for.
func (s *Service) Holds(ctx context.Context, orgID string, withReleased bool) ([]Hold, error) {
	q := `SELECT h.id::text, h.name, h.matter, h.custodian_ids::text[], h.from_at, h.to_at, coalesce(cb.display_name,''), h.created_at,
		h.released_at, coalesce(rb.display_name,''),
		coalesce((SELECT array_agg(p.display_name ORDER BY p.display_name) FROM principals p WHERE p.id = ANY(h.custodian_ids)), '{}')
		FROM legal_holds h LEFT JOIN principals cb ON cb.id=h.created_by LEFT JOIN principals rb ON rb.id=h.released_by
		WHERE h.org_id=$1`
	if !withReleased {
		q += ` AND h.released_at IS NULL`
	}
	rows, err := s.db.Query(ctx, q+` ORDER BY h.created_at DESC`, orgID)
	if err != nil {
		return nil, fmt.Errorf("workspace: read holds: %w", err)
	}
	defer rows.Close()
	var out []Hold
	for rows.Next() {
		var h Hold
		if err := rows.Scan(&h.ID, &h.Name, &h.Matter, &h.Custodians, &h.From, &h.To, &h.CreatedBy, &h.CreatedAt, &h.ReleasedAt, &h.ReleasedBy, &h.CustodianNames); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// DiscoveryQuery is what an eDiscovery search asks for.
type DiscoveryQuery struct {
	Term       string
	Custodians []string
	From, To   *time.Time
	Limit      int
}

// Hit is one thing an eDiscovery search found.
type Hit struct {
	Kind     string
	ID       string
	Author   string
	When     time.Time
	Title    string
	Excerpt  string
	Archived bool
}

// Discover searches messages, documents and file names, archived and retention-swept ones included, and writes the search to
// the audit log. An admin only.
func (s *Service) Discover(ctx context.Context, orgID, actor string, q DiscoveryQuery) ([]Hit, error) {
	if err := s.admin(ctx, orgID, actor); err != nil {
		return nil, err
	}
	q.Term = clean(q.Term)
	if q.Term == "" && len(q.Custodians) == 0 {
		return nil, invalid("give a search term or a custodian")
	}
	if q.Limit <= 0 || q.Limit > 50000 {
		q.Limit = 5000
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q.Term) + "%"
	cust := q.Custodians
	if cust == nil {
		cust = []string{}
	}
	rows, err := s.db.Query(ctx, `
		SELECT kind, id, author, at, title, excerpt, archived FROM (
		  SELECT 'message' AS kind, m.id::text AS id, p.display_name AS author, m.created_at AS at,
		         coalesce(c.name, m.entity_type, '') AS title, left(m.body, 400) AS excerpt, m.deleted_at IS NOT NULL AS archived
		    FROM messages m JOIN principals p ON p.id = m.author_id LEFT JOIN channels c ON c.id = m.channel_id
		   WHERE m.org_id=$1 AND ($2 = '%%' OR m.body ILIKE $2 ESCAPE '\')
		     AND (cardinality($3::uuid[]) = 0 OR m.author_id = ANY($3::uuid[]))
		     AND ($4::timestamptz IS NULL OR m.created_at >= $4) AND ($5::timestamptz IS NULL OR m.created_at <= $5)
		  UNION ALL
		  SELECT 'document', d.id::text, p.display_name, d.updated_at, d.title, left(d.body, 400), d.deleted_at IS NOT NULL
		    FROM documents d JOIN principals p ON p.id = d.owner_id
		   WHERE d.org_id=$1 AND ($2 = '%%' OR d.title ILIKE $2 ESCAPE '\' OR d.body ILIKE $2 ESCAPE '\')
		     AND (cardinality($3::uuid[]) = 0 OR d.owner_id = ANY($3::uuid[]) OR d.created_by = ANY($3::uuid[]))
		     AND ($4::timestamptz IS NULL OR d.updated_at >= $4) AND ($5::timestamptz IS NULL OR d.updated_at <= $5)
		  UNION ALL
		  SELECT 'file', f.id::text, p.display_name, f.created_at, f.filename, f.content_type || ', ' || f.size_bytes || ' bytes', f.deleted_at IS NOT NULL
		    FROM files f JOIN principals p ON p.id = f.uploaded_by
		   WHERE f.org_id=$1 AND ($2 = '%%' OR f.filename ILIKE $2 ESCAPE '\')
		     AND (cardinality($3::uuid[]) = 0 OR f.uploaded_by = ANY($3::uuid[]))
		     AND ($4::timestamptz IS NULL OR f.created_at >= $4) AND ($5::timestamptz IS NULL OR f.created_at <= $5)
		) x ORDER BY at DESC LIMIT $6`, orgID, like, cust, q.From, q.To, q.Limit)
	if err != nil {
		return nil, fmt.Errorf("workspace: search: %w", err)
	}
	defer rows.Close()
	var out []Hit
	for rows.Next() {
		var h Hit
		if err := rows.Scan(&h.Kind, &h.ID, &h.Author, &h.When, &h.Title, &h.Excerpt, &h.Archived); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	err = s.tx(ctx, func(tx pgx.Tx) error {
		return record(ctx, tx, orgID, actor, "ediscovery.search", "ediscovery", "", map[string]any{"term": q.Term, "custodians": cust, "hits": len(out)})
	})
	return out, err
}

// WriteDiscoveryCSV writes hits as CSV.
func WriteDiscoveryCSV(w io.Writer, hits []Hit) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"kind", "id", "author", "when", "title", "excerpt", "archived"}); err != nil {
		return err
	}
	for _, h := range hits {
		if err := cw.Write([]string{h.Kind, h.ID, h.Author, h.When.UTC().Format(time.RFC3339), csvSafe(h.Title), csvSafe(h.Excerpt), strconv.FormatBool(h.Archived)}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// csvSafe stops a spreadsheet running a cell as a formula.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
