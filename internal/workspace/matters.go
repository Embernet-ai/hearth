package workspace

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Matter is a named piece of work that gathers its folders, people, words and dates. See migrations/00090_matters.sql.
type Matter struct {
	ID, Name, Client, Reference string
	Custodians, CustodianNames  []string
	Spaces, SpaceNames          []string
	Terms                       []string
	From, To                    *time.Time
	RetentionDays               *int
	CreatedBy                   string
	CreatedAt                   time.Time
	ClosedAt                    *time.Time
	ClosedBy                    string
}

// Open reports whether the matter is still open.
func (m Matter) Open() bool { return m.ClosedAt == nil }

// MatterInput is what an admin fills in for a matter.
type MatterInput struct {
	Name, Client, Reference string
	Custodians, Spaces      []string
	Terms                   []string
	From, To                *time.Time
	RetentionDays           *int
}

// likeTerm is the pattern SQL needs to find a term anywhere in text, with the term's own wildcards taken out.
const likeTerm = `'%' || replace(replace(replace(tm, '\', '\\'), '%', '\%'), '_', '\_') || '%'`

// inSubtree is true when the space column is one of the matter's folders or below one.
func inSubtree(spaceExpr string) string {
	return `(` + spaceExpr + ` IN (SELECT t.id FROM unnest(mt.space_ids) sp, LATERAL hearth_space_subtree(sp) t))`
}

// matterTest is true when an item belongs to the matter mt. The caller's FROM must bind mt (a row of matters) and the item as alias.
//
//	text      the SQL expression that is searched for the matter's words
//	tsv       the column holding a stored full-text index of the item, or "" when the text is short enough to search as it is
//	author    the column that says whose it is, or "" for an item with no person (stored email)
//	created   the column the matter's dates are checked against
//	inSpace   the SQL that is true when the item sits in the matter's folders
func matterTest(text, tsv, author, created, inSpace string) string {
	// Files and documents carry a stored full-text index, and reading every file's whole extracted text for a pattern took a minute
	// on a real installation, so they are matched on the index (a phrase, as the words are written). A short text is matched as is.
	words := `EXISTS (SELECT 1 FROM unnest(mt.terms) tm WHERE (` + text + `) ILIKE ` + likeTerm + ` ESCAPE '\')`
	if tsv != "" {
		words = `EXISTS (SELECT 1 FROM unnest(mt.terms) tm WHERE ` + tsv + ` @@ phraseto_tsquery('english', tm))`
	}
	byRules := `(cardinality(mt.terms) > 0 OR cardinality(mt.custodian_ids) > 0) AND (cardinality(mt.terms) = 0 OR ` + words + `)`
	if author != "" {
		byRules += ` AND (cardinality(mt.custodian_ids) = 0 OR ` + author + ` = ANY(mt.custodian_ids))`
	} else {
		// Stored email has no person behind it that Hearth knows, so only the matter's words and folders can reach it.
		byRules += ` AND cardinality(mt.terms) > 0`
	}
	return `((` + inSpace + `) OR (` + byRules + `)) AND (mt.from_at IS NULL OR ` + created + ` >= mt.from_at) AND (mt.to_at IS NULL OR ` + created + ` <= mt.to_at)`
}

// matterKind says how each kind of content is tested. The alias is the item's table alias in the caller's query.
func matterKind(kind, a string) string {
	switch kind {
	case ScopeMessages:
		return matterTest(a+`.body`, "", a+`.author_id`, a+`.created_at`,
			`(`+a+`.entity_type = 'document' AND `+inSubtree(`(SELECT dd.space_id FROM documents dd WHERE dd.id = `+a+`.entity_id)`)+`)`)
	case ScopeFiles:
		return matterTest("", a+`.search_tsv`, a+`.uploaded_by`, a+`.created_at`,
			`EXISTS (SELECT 1 FROM entity_links l JOIN documents dd ON dd.id = l.from_id WHERE l.from_type = 'document' AND l.to_type = 'file' AND l.kind = 'attachment' AND l.to_id = `+a+`.id AND `+inSubtree(`dd.space_id`)+`)`)
	case ScopeDocuments:
		return matterTest("", a+`.search_tsv`, a+`.owner_id`, a+`.created_at`, inSubtree(a+`.space_id`))
	default: // email
		return matterTest(a+`.from_addr || ' ' || `+a+`.to_addr || ' ' || `+a+`.subject`, "", "", a+`.received_at`,
			`(`+a+`.entity_type = 'document' AND `+inSubtree(`(SELECT dd.space_id FROM documents dd WHERE dd.id = `+a+`.entity_id)`)+`)`)
	}
}

// inRetainedMatter is true for an item a matter with its own retention period governs.
func inRetainedMatter(scope, a string) string {
	return `EXISTS (SELECT 1 FROM matters mt WHERE mt.org_id = ` + a + `.org_id AND mt.retention_days IS NOT NULL AND ` + matterKind(scope, a) + `)`
}

func cleanList(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range in {
		v = clean(v)
		if v != "" && !seen[strings.ToLower(v)] {
			seen[strings.ToLower(v)] = true
			out = append(out, v)
		}
	}
	return out
}

func (s *Service) checkMatter(ctx context.Context, tx pgx.Tx, orgID string, in *MatterInput) error {
	in.Name, in.Client, in.Reference = clean(in.Name), clean(in.Client), clean(in.Reference)
	if in.Name == "" {
		return invalid("a matter needs a name")
	}
	in.Terms = cleanList(in.Terms)
	in.Custodians = cleanList(in.Custodians)
	in.Spaces = cleanList(in.Spaces)
	if len(in.Terms) == 0 && len(in.Custodians) == 0 && len(in.Spaces) == 0 {
		return invalid("a matter needs a folder, a person or a word to gather its content by")
	}
	if in.From != nil && in.To != nil && in.To.Before(*in.From) {
		return invalid("the end date is before the start date")
	}
	if in.RetentionDays != nil && *in.RetentionDays < 1 {
		return invalid("keep for at least one day, or leave the retention period empty to follow the organisation's policy")
	}
	if len(in.Custodians) > 0 {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM principals WHERE org_id=$1 AND id = ANY($2::uuid[])`, orgID, in.Custodians).Scan(&n); err != nil || n != len(in.Custodians) {
			return invalid("a person on the matter is not a person here")
		}
	}
	if len(in.Spaces) > 0 {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM spaces WHERE org_id=$1 AND id = ANY($2::uuid[])`, orgID, in.Spaces).Scan(&n); err != nil || n != len(in.Spaces) {
			return invalid("a folder on the matter is not a folder here")
		}
	}
	return nil
}

// isDup says a unique-name clash.
func isDup(err error) bool { return err != nil && strings.Contains(err.Error(), "matters_name_idx") }

// CreateMatter opens a matter. An admin only.
func (s *Service) CreateMatter(ctx context.Context, orgID, actor string, in MatterInput) (*Matter, error) {
	if err := s.admin(ctx, orgID, actor); err != nil {
		return nil, err
	}
	id := uuid.NewString()
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if err := s.checkMatter(ctx, tx, orgID, &in); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO matters (id, org_id, name, client, reference, custodian_ids, space_ids, terms, from_at, to_at, retention_days, created_by)
			VALUES ($1,$2,$3,$4,$5,$6::uuid[],$7::uuid[],$8,$9,$10,$11,$12)`, id, orgID, in.Name, in.Client, in.Reference, in.Custodians, in.Spaces, in.Terms, in.From, in.To, in.RetentionDays, actor); err != nil {
			if isDup(err) {
				return fmt.Errorf("%w: a matter called %q is already open here", ErrConflict, in.Name)
			}
			return err
		}
		return record(ctx, tx, orgID, actor, "matter.create", "matter", id, map[string]any{"name": in.Name, "client": in.Client, "retention_days": in.RetentionDays})
	})
	if err != nil {
		return nil, err
	}
	return s.Matter(ctx, orgID, id)
}

// UpdateMatter changes a matter's folders, people, words, dates and retention. An admin only.
func (s *Service) UpdateMatter(ctx context.Context, orgID, actor, id string, in MatterInput) (*Matter, error) {
	if err := s.admin(ctx, orgID, actor); err != nil {
		return nil, err
	}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if err := s.checkMatter(ctx, tx, orgID, &in); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE matters SET name=$3, client=$4, reference=$5, custodian_ids=$6::uuid[], space_ids=$7::uuid[], terms=$8, from_at=$9, to_at=$10, retention_days=$11
			WHERE id=$1 AND org_id=$2`, id, orgID, in.Name, in.Client, in.Reference, in.Custodians, in.Spaces, in.Terms, in.From, in.To, in.RetentionDays)
		if err != nil {
			if isDup(err) {
				return fmt.Errorf("%w: a matter called %q is already here", ErrConflict, in.Name)
			}
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return record(ctx, tx, orgID, actor, "matter.update", "matter", id, map[string]any{"name": in.Name, "retention_days": in.RetentionDays})
	})
	if err != nil {
		return nil, err
	}
	return s.Matter(ctx, orgID, id)
}

// CloseMatter closes or reopens a matter. A closed matter keeps its retention rule and stays searchable. An admin only.
func (s *Service) CloseMatter(ctx context.Context, orgID, actor, id string, closed bool) error {
	if err := s.admin(ctx, orgID, actor); err != nil {
		return err
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		var tag interface{ RowsAffected() int64 }
		var err error
		if closed {
			tag, err = tx.Exec(ctx, `UPDATE matters SET closed_at=now(), closed_by=$3 WHERE id=$1 AND org_id=$2 AND closed_at IS NULL`, id, orgID, actor)
		} else {
			tag, err = tx.Exec(ctx, `UPDATE matters SET closed_at=NULL, closed_by=NULL WHERE id=$1 AND org_id=$2 AND closed_at IS NOT NULL`, id, orgID)
		}
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		action := "matter.reopen"
		if closed {
			action = "matter.close"
		}
		return record(ctx, tx, orgID, actor, action, "matter", id, nil)
	})
}

const matterSelect = `SELECT m.id::text, m.name, m.client, m.reference, m.custodian_ids::text[], m.space_ids::text[], m.terms, m.from_at, m.to_at, m.retention_days,
	coalesce(cb.display_name,''), m.created_at, m.closed_at, coalesce(xb.display_name,''),
	coalesce((SELECT array_agg(p.display_name ORDER BY p.display_name) FROM principals p WHERE p.id = ANY(m.custodian_ids)), '{}'),
	coalesce((SELECT array_agg(sp.name ORDER BY sp.name) FROM spaces sp WHERE sp.id = ANY(m.space_ids)), '{}')
	FROM matters m LEFT JOIN principals cb ON cb.id=m.created_by LEFT JOIN principals xb ON xb.id=m.closed_by`

func scanMatter(row pgx.Row) (*Matter, error) {
	var m Matter
	if err := row.Scan(&m.ID, &m.Name, &m.Client, &m.Reference, &m.Custodians, &m.Spaces, &m.Terms, &m.From, &m.To, &m.RetentionDays,
		&m.CreatedBy, &m.CreatedAt, &m.ClosedAt, &m.ClosedBy, &m.CustodianNames, &m.SpaceNames); err != nil {
		return nil, err
	}
	return &m, nil
}

// Matter reads one matter.
func (s *Service) Matter(ctx context.Context, orgID, id string) (*Matter, error) {
	m, err := scanMatter(s.db.QueryRow(ctx, matterSelect+` WHERE m.org_id=$1 AND m.id=$2`, orgID, id))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("workspace: read matter: %w", err)
	}
	return m, nil
}

// Matters lists the matters, open first. Closed ones come only when asked for.
func (s *Service) Matters(ctx context.Context, orgID string, withClosed bool) ([]Matter, error) {
	q := matterSelect + ` WHERE m.org_id=$1`
	if !withClosed {
		q += ` AND m.closed_at IS NULL`
	}
	rows, err := s.db.Query(ctx, q+` ORDER BY (m.closed_at IS NOT NULL), lower(m.name)`, orgID)
	if err != nil {
		return nil, fmt.Errorf("workspace: read matters: %w", err)
	}
	defer rows.Close()
	var out []Matter
	for rows.Next() {
		m, err := scanMatter(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

// MatterSearch returns every message, document, file and stored email the matter takes in, archived ones included, and writes the
// search to the audit log. An admin only. An optional term narrows it further.
func (s *Service) MatterSearch(ctx context.Context, orgID, actor, id, term string, limit int) ([]Hit, error) {
	if err := s.admin(ctx, orgID, actor); err != nil {
		return nil, err
	}
	m, err := s.Matter(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 50000 {
		limit = 5000
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(clean(term)) + "%"
	rows, err := s.db.Query(ctx, `
		SELECT kind, id, author, at, title, excerpt, archived FROM (
		  SELECT 'message' AS kind, m.id::text AS id, p.display_name AS author, m.created_at AS at,
		         coalesce(c.name, m.entity_type, '') AS title, left(m.body, 400) AS excerpt, m.deleted_at IS NOT NULL AS archived
		    FROM matters mt, messages m JOIN principals p ON p.id = m.author_id LEFT JOIN channels c ON c.id = m.channel_id
		   WHERE mt.id=$1 AND m.org_id=mt.org_id AND (`+matterKind(ScopeMessages, "m")+`) AND ($2 = '%%' OR m.body ILIKE $2 ESCAPE '\')
		  UNION ALL
		  SELECT 'document', d.id::text, p.display_name, d.updated_at, d.title, left(d.body, 400), d.deleted_at IS NOT NULL
		    FROM matters mt, documents d JOIN principals p ON p.id = d.owner_id
		   WHERE mt.id=$1 AND d.org_id=mt.org_id AND (`+matterKind(ScopeDocuments, "d")+`) AND ($2 = '%%' OR d.search_tsv @@ plainto_tsquery('english', $4))
		  UNION ALL
		  SELECT 'file', f.id::text, p.display_name, f.created_at, f.filename, f.content_type || ', ' || f.size_bytes || ' bytes', f.deleted_at IS NOT NULL
		    FROM matters mt, files f JOIN principals p ON p.id = f.uploaded_by
		   WHERE mt.id=$1 AND f.org_id=mt.org_id AND (`+matterKind(ScopeFiles, "f")+`) AND ($2 = '%%' OR f.filename ILIKE $2 ESCAPE '\' OR f.search_tsv @@ plainto_tsquery('english', $4))
		  UNION ALL
		  SELECT 'email', e.id::text, e.from_addr, e.received_at, e.subject, 'to ' || e.to_addr || ', ' || e.direction, false
		    FROM matters mt, email_messages e
		   WHERE mt.id=$1 AND e.org_id=mt.org_id AND (`+matterKind("email", "e")+`) AND ($2 = '%%' OR e.subject ILIKE $2 ESCAPE '\' OR e.from_addr ILIKE $2 ESCAPE '\' OR e.to_addr ILIKE $2 ESCAPE '\')
		) x ORDER BY at DESC LIMIT $3`, m.ID, like, limit, clean(term))
	if err != nil {
		return nil, fmt.Errorf("workspace: matter search: %w", err)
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
	rows.Close()
	mailHits, err := s.matterMail(ctx, orgID, m, term, limit)
	if err != nil {
		return nil, err
	}
	out = append(out, mailHits...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].When.After(out[j].When) })
	err = s.tx(ctx, func(tx pgx.Tx) error {
		return record(ctx, tx, orgID, actor, "ediscovery.matter_search", "matter", m.ID, map[string]any{"matter": m.Name, "term": clean(term), "hits": len(out)})
	})
	return out, err
}

// sweepMatters archives what each matter with its own retention period governs, once it is older than that period, except what a
// legal hold covers. It is part of Sweep.
func (s *Service) sweepMatters(ctx context.Context, orgID string, out map[string]int) error {
	ms, err := s.Matters(ctx, orgID, true)
	if err != nil {
		return err
	}
	for _, m := range ms {
		if m.RetentionDays == nil {
			continue
		}
		cutoff := time.Now().AddDate(0, 0, -*m.RetentionDays)
		for _, scope := range Scopes {
			sc := scopeSQL[scope]
			var ids []string
			err := s.tx(ctx, func(tx pgx.Tx) error {
				rows, err := tx.Query(ctx, `UPDATE `+sc.table+` m SET deleted_at = now()
					FROM matters mt
					WHERE mt.id=$1 AND m.org_id=$2 AND `+sc.live+` AND m.`+sc.created+` < $3 AND (`+matterKind(scope, "m")+`)
					  AND NOT `+protectedSQL("m", sc.author, sc.created)+`
					RETURNING m.id::text`, m.ID, orgID, cutoff)
				if err != nil {
					return err
				}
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
					if _, err := tx.Exec(ctx, `INSERT INTO retention_archived (org_id, scope, item_id, matter_id) VALUES ($1,$2,$3,$4)`, orgID, scope, id, m.ID); err != nil {
						return err
					}
				}
				if len(ids) == 0 {
					return nil
				}
				return record(ctx, tx, orgID, "", "retention.sweep", "matter", m.ID, map[string]any{"scope": scope, "archived": len(ids), "older_than_days": *m.RetentionDays, "matter": m.Name})
			})
			if err != nil {
				return fmt.Errorf("workspace: sweep matter %s %s: %w", m.Name, scope, err)
			}
			out[scope] += len(ids)
		}
	}
	return nil
}

// Folder is a folder a matter can take in, with the path that tells two of the same name apart.
type Folder struct{ ID, Path string }

// Folders lists every folder, by path, for the matter form.
func (s *Service) Folders(ctx context.Context, orgID string) ([]Folder, error) {
	rows, err := s.db.Query(ctx, `SELECT id::text, coalesce(parent_id::text,''), name FROM spaces WHERE org_id=$1`, orgID)
	if err != nil {
		return nil, fmt.Errorf("workspace: folders: %w", err)
	}
	defer rows.Close()
	type node struct{ parent, name string }
	nodes := map[string]node{}
	var ids []string
	for rows.Next() {
		var id, parent, name string
		if err := rows.Scan(&id, &parent, &name); err != nil {
			return nil, err
		}
		nodes[id] = node{parent, name}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Folder, 0, len(ids))
	for _, id := range ids {
		path, cur := nodes[id].name, nodes[id].parent
		for depth := 0; cur != "" && depth < 32; depth++ {
			n, ok := nodes[cur]
			if !ok {
				break
			}
			path, cur = n.name+" / "+path, n.parent
		}
		out = append(out, Folder{ID: id, Path: path})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Path) < strings.ToLower(out[j].Path) })
	return out, nil
}

// matterMail finds the matter's email in the mailboxes on the company's mail server: for each person on the matter (everybody
// when it names no one), the messages that have one of the matter's words, inside its dates. With no words, a person named on the
// matter has all their mail in the dates. A narrowing word must be in the message too.
func (s *Service) matterMail(ctx context.Context, orgID string, m *Matter, narrow string, limit int) ([]Hit, error) {
	if s.mail == nil || (len(m.Terms) == 0 && len(m.Custodians) == 0) {
		return nil, nil
	}
	people := m.Custodians
	if len(people) == 0 {
		rows, err := s.db.Query(ctx, `SELECT id::text FROM principals WHERE org_id=$1 AND kind='user' AND status='active'`, orgID)
		if err != nil {
			return nil, fmt.Errorf("workspace: people for mail: %w", err)
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			people = append(people, id)
		}
		rows.Close()
	}
	words := m.Terms
	if len(words) == 0 {
		words = []string{""}
	}
	var from, to time.Time
	if m.From != nil {
		from = *m.From
	}
	if m.To != nil {
		to = *m.To
	}
	seen := map[string]bool{}
	var out []Hit
	for _, person := range people {
		for _, w := range words {
			found, err := s.mail.SearchMail(ctx, orgID, person, w, from, to, limit)
			if err != nil {
				return nil, fmt.Errorf("workspace: search a mailbox: %w", err)
			}
			for _, h := range found {
				key := person + "|" + h.ID
				if seen[key] {
					continue
				}
				seen[key] = true
				if n := clean(narrow); n != "" && !strings.Contains(strings.ToLower(h.Subject+" "+h.From), strings.ToLower(n)) {
					continue
				}
				out = append(out, Hit{Kind: "email", ID: key, Author: h.From, When: h.When, Title: h.Subject, Excerpt: "in a mailbox on the company's mail server"})
			}
		}
	}
	return out, nil
}
