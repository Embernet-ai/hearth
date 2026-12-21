package crm

// Finding duplicate contacts and companies, and merging them.
//
// The unique indexes already stop two contacts holding the same address and two companies the same domain, so the
// duplicates left are the ones those cannot see: the same person under two addresses, the same name at the same firm,
// the same phone number, the same firm under two spellings of its website. A merge keeps one record (the survivor),
// moves everything that pointed at the others onto it, fills the survivor's blanks from them, and removes them. Nothing
// is lost: the removed record's own values are kept in crm_merges, its email addresses and numbers become the survivor's
// extra ones, and a person who unsubscribed stays unsubscribed.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/jobs"
)

// DupRecord is one record in a group of probable duplicates.
type DupRecord struct {
	ID        string
	Name      string
	Detail    string
	Owner     string
	Deals     int
	Notes     int
	Score     int
	UpdatedAt time.Time
	CreatedAt time.Time
}

// DupGroup is records that look like one. Records are ordered most complete first, so the first is the one to keep.
type DupGroup struct {
	Reason  string
	Records []DupRecord
}

func normWebsite(w string) string {
	w = strings.ToLower(strings.TrimSpace(w))
	if w == "" {
		return ""
	}
	if !strings.Contains(w, "://") {
		w = "http://" + w
	}
	u, err := url.Parse(w)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// maxDupGroups is how many groups the page lists at once. Merging a page's worth shows the next.
const maxDupGroups = 400

// cluster turns the edges found between records into groups: every record joined to another by any rule lands in one group, so a
// person who matches one record by address and another by phone is one group of three, not two groups that fight over her.
func cluster(recs map[string]DupRecord, order []string, edges dsu, why map[string]map[string]bool) []DupGroup {
	byRoot := map[string][]DupRecord{}
	reasons := map[string]map[string]bool{}
	for _, id := range order {
		root := edges.find(id)
		byRoot[root] = append(byRoot[root], recs[id])
		for r := range why[id] {
			if reasons[root] == nil {
				reasons[root] = map[string]bool{}
			}
			reasons[root][r] = true
		}
	}
	var out []DupGroup
	for root, g := range byRoot {
		if len(g) < 2 {
			continue
		}
		sort.SliceStable(g, func(i, j int) bool {
			if g[i].Score != g[j].Score {
				return g[i].Score > g[j].Score
			}
			if !g[i].CreatedAt.Equal(g[j].CreatedAt) {
				return g[i].CreatedAt.Before(g[j].CreatedAt)
			}
			return g[i].ID < g[j].ID
		})
		var rs []string
		for r := range reasons[root] {
			rs = append(rs, r)
		}
		sort.Strings(rs)
		out = append(out, DupGroup{Reason: strings.Join(rs, " and "), Records: g})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if len(out[i].Records) != len(out[j].Records) {
			return len(out[i].Records) > len(out[j].Records)
		}
		return out[i].Records[0].ID < out[j].Records[0].ID
	})
	if len(out) > maxDupGroups {
		out = out[:maxDupGroups]
	}
	return out
}

type contactRow struct {
	rec                DupRecord
	email, phone, comp string
	extraE             []string
}

// Duplicates finds probable duplicates among the contacts or the companies the caller may see.
func (s *Service) Duplicates(ctx context.Context, orgID string, actor core.Subjects, t core.EntityType) ([]DupGroup, error) {
	keys := keysOf(actor)
	edges := dsu{}
	why := map[string]map[string]bool{}
	note := func(id, reason string) {
		if why[id] == nil {
			why[id] = map[string]bool{}
		}
		why[id][reason] = true
	}
	join := func(a, b, reason string) {
		edges.union(a, b)
		note(a, reason)
		note(b, reason)
	}
	recs := map[string]DupRecord{}
	var order []string
	switch t {
	case core.EntityContact:
		rows, err := s.db.Query(ctx, `
			SELECT c.id::text, c.name, c.email, c.extra_emails, coalesce(phone_e164(c.phone), ''),
			       coalesce(c.company_id::text, ''), coalesce(co.name, ''), coalesce(op.display_name, ''),
			       (SELECT count(*) FROM deals d WHERE d.contact_id = c.id AND d.deleted_at IS NULL)::int, c.updated_at, c.created_at,
			       ((c.email <> '')::int + (c.phone <> '')::int + (c.title <> '')::int + (c.notes <> '')::int + (c.linkedin_url <> '')::int
			        + (c.company_id IS NOT NULL)::int + (c.owner_id IS NOT NULL)::int + coalesce(cardinality(c.extra_emails), 0)
			        + coalesce(cardinality(c.extra_phones), 0))::int,
			       coalesce(a.n, 0)::int
			FROM contacts c
			LEFT JOIN companies co ON co.id = c.company_id AND co.deleted_at IS NULL
			LEFT JOIN principals op ON op.id = c.owner_id
			LEFT JOIN (SELECT target_id, count(*) AS n FROM crm_activity_targets WHERE target_type = 'contact' GROUP BY 1) a ON a.target_id = c.id
			WHERE c.org_id = $1 AND c.deleted_at IS NULL AND `+visible("contact", "c", 2), orgID, keys)
		if err != nil {
			return nil, fmt.Errorf("crm: duplicate contacts: %w", err)
		}
		defer rows.Close()
		var all []contactRow
		for rows.Next() {
			var id, name, email, p164, comp, compName, owner string
			var extraE []string
			var deals, fields, acts int
			var upd, created time.Time
			if err := rows.Scan(&id, &name, &email, &extraE, &p164, &comp, &compName, &owner, &deals, &upd, &created, &fields, &acts); err != nil {
				return nil, err
			}
			rec := DupRecord{ID: id, Name: name, Detail: strings.Trim(strings.Join([]string{email, compName}, " · "), " ·"), Owner: owner, Deals: deals,
				Notes: acts, UpdatedAt: upd, CreatedAt: created, Score: fields + 3*deals + min(acts, 10)}
			recs[id] = rec
			order = append(order, id)
			all = append(all, contactRow{rec: rec, email: strings.ToLower(strings.TrimSpace(email)), phone: p164, comp: comp, extraE: extraE})
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		byEmail := map[string]string{}
		byPhone := map[string][]int{}
		byNameCo := map[string]string{}
		byName := map[string][]int{}
		for i, r := range all {
			for _, e := range append([]string{r.email}, r.extraE...) {
				if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
					if first, ok := byEmail[e]; ok {
						join(first, r.rec.ID, "Same email address")
					} else {
						byEmail[e] = r.rec.ID
					}
				}
			}
			if r.phone != "" {
				byPhone[r.phone] = append(byPhone[r.phone], i)
			}
			if k := personKey(r.rec.Name); k != "" {
				if r.comp != "" {
					if first, ok := byNameCo[k+"|"+r.comp]; ok {
						join(first, r.rec.ID, "Same name at the same company")
					} else {
						byNameCo[k+"|"+r.comp] = r.rec.ID
					}
				}
				byName[k] = append(byName[k], i)
			}
		}
		// A phone number joins two people only when their names could be one person: a switchboard is shared by everybody at the firm.
		for _, ix := range byPhone {
			for x := 0; x < len(ix); x++ {
				for y := x + 1; y < len(ix); y++ {
					a, b := all[ix[x]], all[ix[y]]
					if compatibleNames(a.rec.Name, b.rec.Name) {
						join(a.rec.ID, b.rec.ID, "Same phone number")
					}
				}
			}
		}
		// The same full name where one record has no company: the same person when their addresses are at one firm, or one has no address.
		for _, ix := range byName {
			for x := 0; x < len(ix); x++ {
				for y := x + 1; y < len(ix); y++ {
					a, b := all[ix[x]], all[ix[y]]
					if a.comp != "" && b.comp != "" {
						continue
					}
					da, db := mailDomain(a.email), mailDomain(b.email)
					if (da != "" && da == db) || a.email == "" || b.email == "" {
						join(a.rec.ID, b.rec.ID, "Same name, one with no company")
					}
				}
			}
		}
	case core.EntityCompany:
		rows, err := s.db.Query(ctx, `
			SELECT c.id::text, c.name, c.domain, c.website, coalesce(op.display_name, ''),
			       (SELECT count(*) FROM deals d WHERE d.company_id = c.id AND d.deleted_at IS NULL)::int, c.updated_at, c.created_at,
			       ((c.domain <> '')::int + (c.website <> '')::int + (coalesce(c.kind, '') <> '')::int + (c.notes <> '')::int + (c.linkedin_url <> '')::int
			        + (c.address_street <> '')::int + (c.address_city <> '')::int + (c.owner_id IS NOT NULL)::int
			        + (c.annual_revenue_cents IS NOT NULL)::int)::int,
			       (SELECT count(*) FROM contacts p WHERE p.company_id = c.id AND p.deleted_at IS NULL)::int,
			       coalesce(a.n, 0)::int
			FROM companies c LEFT JOIN principals op ON op.id = c.owner_id
			LEFT JOIN (SELECT target_id, count(*) AS n FROM crm_activity_targets WHERE target_type = 'company' GROUP BY 1) a ON a.target_id = c.id
			WHERE c.org_id = $1 AND c.deleted_at IS NULL AND `+visible("company", "c", 2), orgID, keys)
		if err != nil {
			return nil, fmt.Errorf("crm: duplicate companies: %w", err)
		}
		defer rows.Close()
		byName, byHost := map[string]string{}, map[string]string{}
		for rows.Next() {
			var id, name, domain, website, owner string
			var deals, fields, people, acts int
			var upd, created time.Time
			if err := rows.Scan(&id, &name, &domain, &website, &owner, &deals, &upd, &created, &fields, &people, &acts); err != nil {
				return nil, err
			}
			recs[id] = DupRecord{ID: id, Name: name, Detail: strings.Trim(strings.Join([]string{domain, website}, " · "), " ·"), Owner: owner, Deals: deals,
				Notes: acts, UpdatedAt: upd, CreatedAt: created, Score: fields + 3*deals + min(people, 20) + min(acts, 10)}
			order = append(order, id)
			if k := companyKey(name); k != "" {
				if first, ok := byName[k]; ok {
					join(first, id, "Same company name")
				} else {
					byName[k] = id
				}
			}
			for _, h := range []string{normWebsite(website), normWebsite(domain)} {
				if h == "" {
					continue
				}
				if first, ok := byHost[h]; ok {
					if first != id {
						join(first, id, "Same website")
					}
				} else {
					byHost[h] = id
				}
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("%w: duplicates are found among contacts and companies", ErrInvalid)
	}
	return cluster(recs, order, edges, why), nil
}

func unionFold(first []string, more ...[]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, list := range append([][]string{first}, more...) {
		for _, v := range list {
			v = strings.TrimSpace(v)
			if v == "" || seen[strings.ToLower(v)] {
				continue
			}
			seen[strings.ToLower(v)] = true
			out = append(out, v)
		}
	}
	return out
}

func without(list []string, drop string) []string {
	var out []string
	for _, v := range list {
		if !strings.EqualFold(v, drop) {
			out = append(out, v)
		}
	}
	return out
}

// maxMerge is how many records fold into one in a single call.
const maxMerge = 200

// stillLive drops the ids that are archived already. An id that is no record at all stays in the list, so it is refused as unknown.
func (s *Service) stillLive(ctx context.Context, orgID string, t core.EntityType, ids []string) ([]string, error) {
	table := "contacts"
	if t == core.EntityCompany {
		table = "companies"
	}
	rows, err := s.db.Query(ctx, `SELECT id::text FROM `+table+` WHERE org_id = $1 AND id = ANY($2::uuid[]) AND deleted_at IS NOT NULL`, orgID, ids)
	if err != nil {
		return nil, fmt.Errorf("crm: check the records to merge: %w", err)
	}
	defer rows.Close()
	gone := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		gone[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []string
	for _, id := range ids {
		if !gone[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

// archivedAmong says which of the ids are archived records of this kind. An id that is no record at all is refused as unknown.
func (s *Service) archivedAmong(ctx context.Context, orgID string, t core.EntityType, ids []string) (map[string]bool, error) {
	table := "contacts"
	if t == core.EntityCompany {
		table = "companies"
	}
	rows, err := s.db.Query(ctx, `SELECT id::text, deleted_at IS NOT NULL FROM `+table+` WHERE org_id = $1 AND id = ANY($2::uuid[])`, orgID, ids)
	if err != nil {
		return nil, fmt.Errorf("crm: check the records to merge: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	seen := map[string]bool{}
	for rows.Next() {
		var id string
		var gone bool
		if err := rows.Scan(&id, &gone); err != nil {
			return nil, err
		}
		seen[id], out[id] = true, gone
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if !seen[id] {
			return nil, ErrNotFound
		}
	}
	return out, nil
}

// Merge folds the loser records into the survivor, all of one kind. The caller needs edit on all of them: nothing is
// destroyed, because what each removed record held is kept in crm_merges, so this is not the admin act a delete is.
func (s *Service) Merge(ctx context.Context, orgID string, actor core.Subjects, t core.EntityType, survivor string, losers []string) error {
	_, err := s.merge(ctx, orgID, actor, t, survivor, losers, false)
	return err
}

// MergeResult says what a merge did: how many records were folded in, and how many rows moved to the survivor, by table.
type MergeResult struct {
	Folded int
	Moved  map[string]int
}

// Total is every row that moved to the survivor.
func (r MergeResult) Total() int {
	n := 0
	for _, c := range r.Moved {
		n += c
	}
	return n
}

// MergeExact folds the named losers into the survivor the way Merge does, except that a loser that is archived already is folded too:
// whatever still points at it moves to the survivor, and it stays archived. The Duplicates page uses Merge, where an already merged record
// is a stale page and no error; a person who names a record to fold in (hearthctl crm-dedupe -into -from) means that record, archived or not.
func (s *Service) MergeExact(ctx context.Context, orgID string, actor core.Subjects, t core.EntityType, survivor string, losers []string) (MergeResult, error) {
	return s.merge(ctx, orgID, actor, t, survivor, losers, true)
}

func (s *Service) merge(ctx context.Context, orgID string, actor core.Subjects, t core.EntityType, survivor string, losers []string, exact bool) (MergeResult, error) {
	res := MergeResult{Moved: map[string]int{}}
	if t != core.EntityContact && t != core.EntityCompany {
		return res, fmt.Errorf("%w: only contacts and companies are merged", ErrInvalid)
	}
	survivor = strings.TrimSpace(survivor)
	var ls []string
	for _, l := range losers {
		l = strings.TrimSpace(l)
		if l != "" && l != survivor {
			ls = append(ls, l)
		}
	}
	if _, err := uuid.Parse(survivor); err != nil {
		return res, fmt.Errorf("%w: that is not a record id", ErrInvalid)
	}
	for _, l := range ls {
		if _, err := uuid.Parse(l); err != nil {
			return res, fmt.Errorf("%w: that is not a record id", ErrInvalid)
		}
	}
	if survivor == "" || len(ls) == 0 {
		return res, fmt.Errorf("%w: pick the record to keep and at least one to fold into it", ErrInvalid)
	}
	if len(ls) > maxMerge {
		return res, fmt.Errorf("%w: at most %d at a time", ErrInvalid, maxMerge)
	}
	if err := s.authz.Require(ctx, actor, core.Ref{Type: t, ID: survivor}, core.AccessEdit); err != nil {
		return res, ErrNotFound
	}
	// A record that an earlier merge already folded away is not a failure: the page the person was looking at is older than the data,
	// and the merge they asked for is done as far as that record goes.
	var archived map[string]bool
	if exact {
		var err error
		if archived, err = s.archivedAmong(ctx, orgID, t, ls); err != nil {
			return res, err
		}
	} else {
		var err error
		if ls, err = s.stillLive(ctx, orgID, t, ls); err != nil {
			return res, err
		}
		if len(ls) == 0 {
			return res, nil
		}
	}
	for _, l := range ls {
		if err := s.authz.Require(ctx, actor, core.Ref{Type: t, ID: l}, core.AccessEdit); err != nil {
			return res, ErrNotFound
		}
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return res, fmt.Errorf("crm: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, l := range ls {
		var moved map[string]int
		if t == core.EntityContact {
			moved, err = mergeContact(ctx, tx, orgID, actor.Principal(), survivor, l, archived[l])
		} else {
			moved, err = mergeCompany(ctx, tx, orgID, actor.Principal(), survivor, l, archived[l])
		}
		if err != nil {
			return res, err
		}
		res.Folded++
		for k, v := range moved {
			res.Moved[k] += v
		}
	}
	if err := jobs.Publish(ctx, tx, jobs.EventSpec{OrgID: orgID, EntityType: string(t), EntityID: survivor,
		Event: jobs.EventUpdated, ActorID: actor.Principal(), Payload: map[string]any{"merged": len(ls)}}); err != nil {
		return res, err
	}
	return res, tx.Commit(ctx)
}

func recordMerge(ctx context.Context, tx pgx.Tx, orgID, by string, t core.EntityType, survivor, loser string, snapshot any) error {
	b, _ := json.Marshal(snapshot)
	_, err := tx.Exec(ctx, `INSERT INTO crm_merges (id, org_id, entity_type, survivor_id, loser_id, merged_by, loser)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, uuid.NewString(), orgID, string(t), survivor, loser, by, b)
	if err != nil {
		return fmt.Errorf("crm: record merge: %w", err)
	}
	return nil
}

// repoint moves everything that names the loser onto the survivor, in one table at a time.
// It returns how many rows moved, by table, so a caller can say what a merge did.
func repoint(ctx context.Context, tx pgx.Tx, t core.EntityType, survivor, loser string) (map[string]int, error) {
	typ := string(t)
	stmts := []string{
		`UPDATE crm_followups SET target_id = $2 WHERE target_type = $1 AND target_id = $3`,
		`INSERT INTO crm_activity_targets (activity_id, target_type, target_id)
		   SELECT activity_id, target_type, $2::uuid FROM crm_activity_targets WHERE target_type = $1 AND target_id = $3::uuid
		   ON CONFLICT DO NOTHING`,
		`DELETE FROM crm_activity_targets WHERE target_type = $1 AND target_id = $3::uuid`,
		// A person who starred both keeps the star on the survivor, still live if either was. The loser's own star
		// cannot move (one star per person and record), so it stays on the archived loser, archived itself:
		// nothing is deleted.
		`UPDATE crm_favorites g SET deleted_at = NULL WHERE g.entity_type = $1 AND g.entity_id = $2::uuid AND g.deleted_at IS NOT NULL
		   AND EXISTS (SELECT 1 FROM crm_favorites f WHERE f.entity_type = $1 AND f.entity_id = $3::uuid
		       AND f.principal_id = g.principal_id AND f.deleted_at IS NULL)`,
		`UPDATE crm_favorites f SET deleted_at = COALESCE(f.deleted_at, now()) WHERE f.entity_type = $1 AND f.entity_id = $3::uuid
		   AND EXISTS (SELECT 1 FROM crm_favorites g WHERE g.entity_type = $1 AND g.entity_id = $2::uuid AND g.principal_id = f.principal_id)`,
		`UPDATE crm_favorites SET entity_id = $2::uuid WHERE entity_type = $1 AND entity_id = $3::uuid
		   AND NOT EXISTS (SELECT 1 FROM crm_favorites g WHERE g.entity_type = $1 AND g.entity_id = $2::uuid AND g.principal_id = crm_favorites.principal_id)`,
		`UPDATE entity_links SET from_id = $2::uuid WHERE from_type = $1 AND from_id = $3::uuid
		   AND NOT EXISTS (SELECT 1 FROM entity_links x WHERE x.from_type = entity_links.from_type AND x.from_id = $2::uuid
		       AND x.to_type = entity_links.to_type AND x.to_id = entity_links.to_id AND x.kind = entity_links.kind)`,
		`UPDATE entity_links SET to_id = $2::uuid WHERE to_type = $1 AND to_id = $3::uuid
		   AND NOT EXISTS (SELECT 1 FROM entity_links x WHERE x.to_type = entity_links.to_type AND x.to_id = $2::uuid
		       AND x.from_type = entity_links.from_type AND x.from_id = entity_links.from_id AND x.kind = entity_links.kind)`,
	}
	// Everything a record carries besides its own columns: mail filed against it, the rows that tie it to the system it was imported from
	// (so the next import updates the survivor instead of making the record again), its watchers, and its custom fields. A field the
	// survivor has stays; one it lacks comes across; the mailing lists a person is on are the union of both.
	stmts = append(stmts,
		`UPDATE email_messages SET entity_id = $2::uuid WHERE entity_type = $1 AND entity_id = $3::uuid`,
		`UPDATE external_refs SET entity_id = $2::uuid WHERE entity_type = $1 AND entity_id = $3::uuid`,
		`UPDATE hubspot_import_records SET entity_id = $2::uuid WHERE object = CASE WHEN $1 = 'company' THEN 'companies' ELSE 'contacts' END AND entity_id = $3::uuid`,
		`UPDATE connector_links SET entity_id = $2::uuid WHERE entity_type = $1 AND entity_id = $3::uuid`,
		`UPDATE watches SET entity_id = $2::uuid WHERE entity_type = $1 AND entity_id = $3::uuid
		   AND NOT EXISTS (SELECT 1 FROM watches w WHERE w.principal_id = watches.principal_id AND w.entity_type = $1 AND w.entity_id = $2::uuid)`,
		`UPDATE property_values v SET value = to_jsonb(coalesce((SELECT string_agg(k, ',' ORDER BY ord) FROM (
		     SELECT k, min(ord) AS ord FROM (
		       SELECT btrim(x) AS k, o AS ord FROM regexp_split_to_table(coalesce(v.value #>> '{}', ''), ',') WITH ORDINALITY AS a(x, o)
		       UNION ALL
		       SELECT btrim(x), o + 100000 FROM regexp_split_to_table(coalesce(l.value #>> '{}', ''), ',') WITH ORDINALITY AS b(x, o)) u
		     WHERE k <> '' GROUP BY k) m), '')), updated_at = now()
		   FROM property_values l JOIN property_defs d ON d.id = l.def_id AND d.key = 'notify_lists'
		   WHERE v.entity_type = $1 AND v.entity_id = $2::uuid AND l.entity_type = $1 AND l.entity_id = $3::uuid AND l.def_id = v.def_id`,
		`UPDATE property_values SET entity_id = $2::uuid, updated_at = now() WHERE entity_type = $1 AND entity_id = $3::uuid
		   AND NOT EXISTS (SELECT 1 FROM property_values x WHERE x.entity_type = $1 AND x.entity_id = $2::uuid AND x.def_id = property_values.def_id)`)
	switch t {
	case core.EntityContact:
		stmts = append(stmts,
			`INSERT INTO contact_type_links (contact_id, type_id) SELECT $2::uuid, type_id FROM contact_type_links WHERE $1 = 'contact' AND contact_id = $3::uuid ON CONFLICT DO NOTHING`,
			`UPDATE mautic_links SET contact_id = $2::uuid WHERE $1 = 'contact' AND contact_id = $3::uuid
			   AND NOT EXISTS (SELECT 1 FROM mautic_links x WHERE x.contact_id = $2::uuid)`,
			`UPDATE deals SET contact_id = $2::uuid, updated_at = now() WHERE $1 = 'contact' AND contact_id = $3::uuid`,
			`UPDATE calls SET contact_id = $2::uuid WHERE $1 = 'contact' AND contact_id = $3::uuid`,
			`UPDATE connector_mail SET contact_id = $2::uuid WHERE $1 = 'contact' AND contact_id = $3::uuid`,
			`INSERT INTO contact_tags (contact_id, tag) SELECT $2::uuid, tag FROM contact_tags WHERE $1 = 'contact' AND contact_id = $3::uuid ON CONFLICT DO NOTHING`)
	case core.EntityCompany:
		stmts = append(stmts,
			`UPDATE contacts SET archived_company_id = $2::uuid WHERE $1 = 'company' AND archived_company_id = $3::uuid`,
			`UPDATE mautic_company_links SET company_id = $2::uuid WHERE $1 = 'company' AND company_id = $3::uuid
			   AND NOT EXISTS (SELECT 1 FROM mautic_company_links x WHERE x.company_id = $2::uuid)`,
			`UPDATE deals SET company_id = $2::uuid, updated_at = now() WHERE $1 = 'company' AND company_id = $3::uuid`,
			`UPDATE contacts SET company_id = $2::uuid, updated_at = now() WHERE $1 = 'company' AND company_id = $3::uuid`,
			`UPDATE parts SET supplier_id = $2::uuid WHERE $1 = 'company' AND supplier_id = $3::uuid`,
			// A company's sites go with it. Two active sites of one name cannot share a company (company_sites_name_idx), so a
			// site whose name the survivor already has keeps it with the merged company's name added; nothing is dropped.
			`UPDATE company_sites s SET company_id = $2::uuid, updated_at = now(),
			   name = CASE WHEN s.deleted_at IS NULL AND EXISTS (SELECT 1 FROM company_sites x WHERE x.company_id = $2::uuid AND x.deleted_at IS NULL
			         AND lower(btrim(x.name)) = lower(btrim(s.name)))
			     THEN s.name || ' (' || (SELECT name FROM companies WHERE id = $3::uuid) || ')' ELSE s.name END
			 WHERE $1 = 'company' AND s.company_id = $3::uuid`,
			`INSERT INTO company_tags (company_id, tag) SELECT $2::uuid, tag FROM company_tags WHERE $1 = 'company' AND company_id = $3::uuid ON CONFLICT DO NOTHING`,
			`INSERT INTO company_type_links (company_id, type_id) SELECT $2::uuid, type_id FROM company_type_links WHERE $1 = 'company' AND company_id = $3::uuid ON CONFLICT DO NOTHING`)
	}
	// The three values are a fixed type name and two ids that Merge has already parsed as UUIDs, so they are written into
	// the statements; that way a statement need not mention every one of them.
	lit := strings.NewReplacer("$1", "'"+typ+"'", "$2", "'"+survivor+"'", "$3", "'"+loser+"'")
	moved := map[string]int{}
	for _, q := range stmts {
		tag, err := tx.Exec(ctx, lit.Replace(q))
		if err != nil {
			return nil, fmt.Errorf("crm: move records to the survivor: %w", err)
		}
		// Only the statements that move or copy rows are counted; the delete that follows a copy would count them twice.
		if m := movedTable.FindStringSubmatch(q); m != nil && tag.RowsAffected() > 0 {
			moved[m[1]] += int(tag.RowsAffected())
		}
	}
	return moved, nil
}

var movedTable = regexp.MustCompile(`(?i)^\s*(?:UPDATE|INSERT INTO)\s+(\w+)`)

func mergeContact(ctx context.Context, tx pgx.Tx, orgID, by, survivor, loser string, loserArchived bool) (map[string]int, error) {
	type row struct {
		Name, Email, Phone, Title, Notes, LinkedIn string
		Company, Owner                             *string
		ExtraE, ExtraP                             []string
		OptOutAt                                   *time.Time
		OptOutReason                               string
	}
	read := func(id string, archivedOK bool) (row, error) {
		var r row
		err := tx.QueryRow(ctx, `SELECT name, email, phone, title, notes, linkedin_url, company_id::text, owner_id::text, extra_emails, extra_phones,
			marketing_opt_out_at, marketing_opt_out_reason FROM contacts WHERE id=$1 AND org_id=$2 AND (deleted_at IS NULL OR $3) FOR UPDATE`, id, orgID, archivedOK).
			Scan(&r.Name, &r.Email, &r.Phone, &r.Title, &r.Notes, &r.LinkedIn, &r.Company, &r.Owner, &r.ExtraE, &r.ExtraP, &r.OptOutAt, &r.OptOutReason)
		if errors.Is(err, pgx.ErrNoRows) {
			return r, ErrNotFound
		}
		return r, err
	}
	sv, err := read(survivor, false)
	if err != nil {
		return nil, err
	}
	lo, err := read(loser, loserArchived)
	if err != nil {
		return nil, err
	}
	if err := recordMerge(ctx, tx, orgID, by, core.EntityContact, survivor, loser, lo); err != nil {
		return nil, err
	}
	// Remove the loser first: it frees its address for the unique index before the survivor takes it.
	if _, err := tx.Exec(ctx, `UPDATE contacts SET deleted_at=COALESCE(deleted_at, now()), updated_at=now() WHERE id=$1`, loser); err != nil {
		return nil, fmt.Errorf("crm: remove the merged contact: %w", err)
	}
	moved, err := repoint(ctx, tx, core.EntityContact, survivor, loser)
	if err != nil {
		return nil, err
	}
	email := sv.Email
	if email == "" {
		email = lo.Email
	}
	emails := without(unionFold(sv.ExtraE, lo.ExtraE, []string{sv.Email, lo.Email}), email)
	phone := sv.Phone
	if phone == "" {
		phone = lo.Phone
	}
	phones := unionFold(sv.ExtraP, lo.ExtraP, []string{sv.Phone, lo.Phone})
	phones = without(phones, phone)
	notes := sv.Notes
	if n := strings.TrimSpace(lo.Notes); n != "" {
		notes = strings.TrimSpace(notes + "\n\nFrom " + lo.Name + " (merged): " + n)
	}
	pick := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	company, owner := sv.Company, sv.Owner
	if company == nil {
		company = lo.Company
	}
	if owner == nil {
		owner = lo.Owner
	}
	// An unsubscribe is the person's and is never undone: if either record had one, the survivor has it.
	optAt, optWhy := sv.OptOutAt, sv.OptOutReason
	if optAt == nil && lo.OptOutAt != nil {
		optAt, optWhy = lo.OptOutAt, lo.OptOutReason
	}
	if _, err := tx.Exec(ctx, `UPDATE contacts SET email=$3, extra_emails=$4, phone=$5, extra_phones=$6, title=$7, linkedin_url=$8,
		notes=$9, company_id=$10::uuid, owner_id=$11::uuid, marketing_opt_out_at=$12, marketing_opt_out_reason=$13, updated_at=now()
		WHERE id=$1 AND org_id=$2`, survivor, orgID, email, emptyIfNil(emails), phone, emptyIfNil(phones), pick(sv.Title, lo.Title),
		pick(sv.LinkedIn, lo.LinkedIn), notes, company, owner, optAt, optWhy); err != nil {
		return nil, fmt.Errorf("crm: fill the surviving contact: %w", err)
	}
	if loserArchived {
		// It was archived already, so its removal was announced when that happened.
		return moved, nil
	}
	if err := jobs.Publish(ctx, tx, jobs.EventSpec{OrgID: orgID, EntityType: string(core.EntityContact), EntityID: loser,
		Event: jobs.EventDeleted, ActorID: by, Payload: map[string]any{"merged_into": survivor}}); err != nil {
		return nil, err
	}
	return moved, nil
}

func emptyIfNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

func mergeCompany(ctx context.Context, tx pgx.Tx, orgID, by, survivor, loser string, loserArchived bool) (map[string]int, error) {
	type row struct {
		Name, Domain, Kind, Notes, Website, LinkedIn, Street, City, State, Postcode, Country, Currency, TaxID string
		Owner                                                                                                 *string
		Revenue                                                                                               *int64
	}
	read := func(id string, archivedOK bool) (row, error) {
		var r row
		err := tx.QueryRow(ctx, `SELECT name, domain, coalesce(kind,''), notes, website, linkedin_url, address_street, address_city, address_state,
			address_postcode, address_country, revenue_currency, coalesce(tax_id,''), owner_id::text, annual_revenue_cents
			FROM companies WHERE id=$1 AND org_id=$2 AND (deleted_at IS NULL OR $3) FOR UPDATE`, id, orgID, archivedOK).
			Scan(&r.Name, &r.Domain, &r.Kind, &r.Notes, &r.Website, &r.LinkedIn, &r.Street, &r.City, &r.State, &r.Postcode, &r.Country, &r.Currency, &r.TaxID, &r.Owner, &r.Revenue)
		if errors.Is(err, pgx.ErrNoRows) {
			return r, ErrNotFound
		}
		return r, err
	}
	sv, err := read(survivor, false)
	if err != nil {
		return nil, err
	}
	lo, err := read(loser, loserArchived)
	if err != nil {
		return nil, err
	}
	if err := recordMerge(ctx, tx, orgID, by, core.EntityCompany, survivor, loser, lo); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE companies SET deleted_at=COALESCE(deleted_at, now()), updated_at=now() WHERE id=$1`, loser); err != nil {
		return nil, fmt.Errorf("crm: remove the merged company: %w", err)
	}
	moved, err := repoint(ctx, tx, core.EntityCompany, survivor, loser)
	if err != nil {
		return nil, err
	}
	pick := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	notes := sv.Notes
	if n := strings.TrimSpace(lo.Notes); n != "" {
		notes = strings.TrimSpace(notes + "\n\nFrom " + lo.Name + " (merged): " + n)
	}
	owner, revenue := sv.Owner, sv.Revenue
	if owner == nil {
		owner = lo.Owner
	}
	if revenue == nil {
		revenue = lo.Revenue
	}
	if _, err := tx.Exec(ctx, `UPDATE companies SET domain=$3, kind=COALESCE(NULLIF($4,''), kind), notes=$5, website=$6, linkedin_url=$7, address_street=$8, address_city=$9,
		address_state=$10, address_postcode=$11, address_country=$12, tax_id=$13, owner_id=$14::uuid, annual_revenue_cents=$15, updated_at=now()
		WHERE id=$1 AND org_id=$2`, survivor, orgID, pick(sv.Domain, lo.Domain), pick(sv.Kind, lo.Kind), notes, pick(sv.Website, lo.Website),
		pick(sv.LinkedIn, lo.LinkedIn), pick(sv.Street, lo.Street), pick(sv.City, lo.City), pick(sv.State, lo.State), pick(sv.Postcode, lo.Postcode),
		pick(sv.Country, lo.Country), pick(sv.TaxID, lo.TaxID), owner, revenue); err != nil {
		return nil, fmt.Errorf("crm: fill the surviving company: %w", err)
	}
	if loserArchived {
		// It was archived already, so its removal was announced when that happened.
		return moved, nil
	}
	if err := jobs.Publish(ctx, tx, jobs.EventSpec{OrgID: orgID, EntityType: string(core.EntityCompany), EntityID: loser,
		Event: jobs.EventDeleted, ActorID: by, Payload: map[string]any{"merged_into": survivor}}); err != nil {
		return nil, err
	}
	return moved, nil
}
