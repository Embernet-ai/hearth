// Package orgreshape moves Hearth's departments into the shape the company asked for: an Executive department with Finance, Operations and
// HR inside it, Sales holding Marketing and Sales Pipeline, the duplicate top-level folders folded into their areas, and the areas nobody
// uses archived. It is run by hearthctl org-reshape, once, and again harmlessly: every step looks at what is there and does only what is
// missing.
//
// Nothing is lost. A move re-parents a space, so its documents, tasks, comments, files, history, links, grants and people stay exactly where
// they are. A merge carries the loser's documents, children, people, managers and grants into the keeper and archives the loser, and
// space_moves records where it went so an old link opens the keeper. An archive soft-deletes, as every delete in Hearth does, and writes
// an audit row for each; it is restorable.
package orgreshape

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/audit"
	"github.com/Embernet-ai/hearth/internal/core"
)

// Options says what to do.
type Options struct {
	OrgID string
	// ActorID is the super admin the changes are recorded under.
	ActorID string
	// Executives are the principals (ids) who run the company: they are filed under Executive and see everything inside it.
	Executives []string
	// DryRun does everything and rolls it back, so the report is exactly what a real run would produce.
	DryRun bool
	// ArchiveKnowledgeBase archives the Knowledge base area too; the lead turns it on once the EmberOps move has verified.
	ArchiveKnowledgeBase bool
}

// Count is what one area holds.
type Count struct {
	Spaces, Documents, Tasks, Versions, Comments, DocGrants int
}

// Totals are the whole organisation, archived included, so a reshape that loses anything shows.
type Totals struct {
	Documents, Versions, Comments, Grants, Spaces int
}

// Report is what a run did and what it found.
type Report struct {
	DryRun       bool
	Steps        []string
	Before       map[string]Count
	After        map[string]Count
	TotalsBefore Totals
	TotalsAfter  Totals
}

// norm is how names are compared: case, spaces and punctuation do not make two spaces different.
const norm = `regexp_replace(lower(%s), '[^a-z0-9]+', '', 'g')`

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// normName is norm in Go.
func normName(s string) string { return nonAlnum.ReplaceAllString(strings.ToLower(s), "") }

func n(col string) string { return fmt.Sprintf(norm, col) }

type run struct {
	ctx context.Context
	tx  pgx.Tx
	o   Options
	rep *Report
}

func (r *run) say(format string, a ...any) {
	r.rep.Steps = append(r.rep.Steps, fmt.Sprintf(format, a...))
}

// Run reshapes the organisation.
func Run(ctx context.Context, db *pgxpool.Pool, o Options) (*Report, error) {
	if o.OrgID == "" || o.ActorID == "" {
		return nil, errors.New("orgreshape: an organisation and an acting admin are required")
	}
	if len(o.Executives) == 0 {
		return nil, errors.New("orgreshape: name the executives")
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "plant:"+o.OrgID); err != nil {
		return nil, err
	}
	r := &run{ctx: ctx, tx: tx, o: o, rep: &Report{DryRun: o.DryRun}}
	if r.rep.Before, err = r.counts(); err != nil {
		return nil, err
	}
	if r.rep.TotalsBefore, err = r.totals(); err != nil {
		return nil, err
	}
	steps := []struct {
		name string
		do   func() error
	}{{"fold Ops into Operations", r.foldDuplicates}, {"archive", r.archive}, {"build Executive", r.build}, {"move", r.moves}, {"channels", r.channels}, {"executives see all", r.executivesSeeAll}}
	for _, s := range steps {
		if err := s.do(); err != nil {
			return nil, fmt.Errorf("orgreshape: step %q after %v: %w", s.name, r.rep.Steps, err)
		}
	}
	if r.rep.After, err = r.counts(); err != nil {
		return nil, err
	}
	if r.rep.TotalsAfter, err = r.totals(); err != nil {
		return nil, err
	}
	if a, b := r.rep.TotalsBefore, r.rep.TotalsAfter; a.Documents != b.Documents || a.Versions != b.Versions || a.Comments != b.Comments || a.Grants < 0 {
		return r.rep, fmt.Errorf("orgreshape: documents, versions or comments changed in count (before %+v, after %+v): nothing was written", a, b)
	}
	if !o.DryRun {
		if err := audit.Record(ctx, tx, audit.Entry{OrgID: o.OrgID, ActorID: o.ActorID, Action: "org.reshape", EntityType: "org", EntityID: o.OrgID,
			Before: r.rep.TotalsBefore, After: r.rep.TotalsAfter}); err != nil {
			return nil, err
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
	}
	return r.rep, nil
}

// ---------------------------------------------------------------------------
// reading

func (r *run) one(q string, a ...any) (string, error) {
	var id *string
	if err := r.tx.QueryRow(r.ctx, q, a...).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", err
	}
	if id == nil {
		return "", nil
	}
	return *id, nil
}

// root finds a live top-level space by name. When several match (a folder and an area of the same name), the area, then the one holding
// the most documents, is the one that stays.
func (r *run) root(name string) (string, error) {
	return r.one(`SELECT s.id::text FROM spaces s WHERE s.org_id=$1 AND s.parent_id IS NULL AND s.deleted_at IS NULL AND `+n("s.name")+` = $2
		ORDER BY (s.kind='area') DESC, (SELECT count(*) FROM documents d WHERE d.space_id=s.id AND d.deleted_at IS NULL) DESC, s.created_at LIMIT 1`,
		r.o.OrgID, normName(name))
}

func (r *run) child(parent, name string) (string, error) {
	return r.one(`SELECT s.id::text FROM spaces s WHERE s.org_id=$1 AND s.parent_id=$2::uuid AND s.deleted_at IS NULL AND `+n("s.name")+` = $3 LIMIT 1`,
		r.o.OrgID, parent, normName(name))
}

func (r *run) parentOf(id string) (string, error) {
	return r.one(`SELECT parent_id::text FROM spaces WHERE id=$1::uuid`, id)
}

func (r *run) rootsLike(prefix string) ([]string, error) {
	rows, err := r.tx.Query(r.ctx, `SELECT id::text FROM spaces WHERE org_id=$1 AND parent_id IS NULL AND deleted_at IS NULL AND `+n("name")+` LIKE $2 ORDER BY created_at`,
		r.o.OrgID, normName(prefix)+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

const subtree = `WITH RECURSIVE st AS (
	SELECT id, 0 AS depth FROM spaces WHERE id = $1::uuid AND deleted_at IS NULL
  UNION ALL
	SELECT c.id, st.depth + 1 FROM spaces c JOIN st ON c.parent_id = st.id WHERE c.deleted_at IS NULL AND st.depth < 12)`

func (r *run) counts() (map[string]Count, error) {
	roots, err := r.tx.Query(r.ctx, `SELECT id::text, name FROM spaces WHERE org_id=$1 AND parent_id IS NULL AND deleted_at IS NULL`, r.o.OrgID)
	if err != nil {
		return nil, err
	}
	type rn struct{ id, name string }
	var rs []rn
	for roots.Next() {
		var x rn
		if err := roots.Scan(&x.id, &x.name); err != nil {
			roots.Close()
			return nil, err
		}
		rs = append(rs, x)
	}
	roots.Close()
	out := map[string]Count{}
	for _, x := range rs {
		var c Count
		if err := r.tx.QueryRow(r.ctx, subtree+`
			SELECT (SELECT count(*) FROM st),
			       (SELECT count(*) FROM documents d JOIN st ON st.id=d.space_id WHERE d.deleted_at IS NULL),
			       (SELECT count(*) FROM documents d JOIN st ON st.id=d.space_id WHERE d.deleted_at IS NULL AND d.kind='task'),
			       (SELECT count(*) FROM document_versions v JOIN documents d ON d.id=v.document_id JOIN st ON st.id=d.space_id WHERE d.deleted_at IS NULL),
			       (SELECT count(*) FROM messages m JOIN documents d ON m.entity_type='document' AND m.entity_id=d.id JOIN st ON st.id=d.space_id WHERE d.deleted_at IS NULL),
			       (SELECT count(*) FROM grants g JOIN documents d ON g.entity_type='document' AND g.entity_id=d.id JOIN st ON st.id=d.space_id WHERE d.deleted_at IS NULL)`,
			x.id).Scan(&c.Spaces, &c.Documents, &c.Tasks, &c.Versions, &c.Comments, &c.DocGrants); err != nil {
			return nil, err
		}
		prev := out[x.name]
		out[x.name] = Count{prev.Spaces + c.Spaces, prev.Documents + c.Documents, prev.Tasks + c.Tasks, prev.Versions + c.Versions, prev.Comments + c.Comments, prev.DocGrants + c.DocGrants}
	}
	return out, nil
}

func (r *run) totals() (Totals, error) {
	var t Totals
	err := r.tx.QueryRow(r.ctx, `SELECT (SELECT count(*) FROM documents WHERE org_id=$1),
		(SELECT count(*) FROM document_versions v JOIN documents d ON d.id=v.document_id WHERE d.org_id=$1),
		(SELECT count(*) FROM messages WHERE org_id=$1 AND entity_type='document'),
		(SELECT count(*) FROM grants WHERE org_id=$1 AND entity_type='document'),
		(SELECT count(*) FROM spaces WHERE org_id=$1)`, r.o.OrgID).Scan(&t.Documents, &t.Versions, &t.Comments, &t.Grants, &t.Spaces)
	return t, err
}

// ---------------------------------------------------------------------------
// merging, moving, archiving

// merge folds loser into keeper: children (merged where the names meet), documents and every other thing filed in it, its people,
// managers and grants. The loser is archived and space_moves points its old address at the keeper.
func (r *run) merge(loser, keeper string, depth int) error {
	if loser == keeper {
		return nil
	}
	if depth > 12 {
		return errors.New("orgreshape: the tree is deeper than it should be")
	}
	rows, err := r.tx.Query(r.ctx, `SELECT id::text, name FROM spaces WHERE parent_id=$1::uuid AND deleted_at IS NULL ORDER BY created_at`, loser)
	if err != nil {
		return err
	}
	type kid struct{ id, name string }
	var kids []kid
	for rows.Next() {
		var k kid
		if err := rows.Scan(&k.id, &k.name); err != nil {
			rows.Close()
			return err
		}
		kids = append(kids, k)
	}
	rows.Close()
	for _, k := range kids {
		twin, err := r.child(keeper, k.name)
		if err != nil {
			return err
		}
		if twin != "" {
			if err := r.merge(k.id, twin, depth+1); err != nil {
				return err
			}
		} else if _, err := r.tx.Exec(r.ctx, `UPDATE spaces SET parent_id=$2::uuid, updated_at=now() WHERE id=$1::uuid`, k.id, keeper); err != nil {
			return err
		}
	}
	for _, q := range []string{
		`UPDATE documents SET space_id=$2::uuid WHERE space_id=$1::uuid`,
		`UPDATE calendar_events SET space_id=$2::uuid WHERE space_id=$1::uuid`,
		`UPDATE canvases SET space_id=$2::uuid WHERE space_id=$1::uuid`,
		`UPDATE connector_calendars SET space_id=$2::uuid WHERE space_id=$1::uuid`,
		`UPDATE inbound_addresses SET space_id=$2::uuid WHERE space_id=$1::uuid`,
		`UPDATE rules SET space_id=$2::uuid WHERE space_id=$1::uuid`,
		`UPDATE saved_views SET space_id=$2::uuid WHERE space_id=$1::uuid`,
		`UPDATE department_request_spaces a SET space_id=$2::uuid WHERE a.space_id=$1::uuid AND NOT EXISTS (
			SELECT 1 FROM department_request_spaces b WHERE b.space_id=$2::uuid AND b.request_id=a.request_id)`,
		`INSERT INTO principal_departments (org_id, principal_id, space_id) SELECT org_id, principal_id, $2::uuid FROM principal_departments WHERE space_id=$1::uuid ON CONFLICT DO NOTHING`,
		`INSERT INTO space_managers (org_id, space_id, principal_id) SELECT org_id, $2::uuid, principal_id FROM space_managers WHERE space_id=$1::uuid ON CONFLICT DO NOTHING`,
		`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by, granted_at, expires_at)
			SELECT gen_random_uuid(), org_id, 'space', $2::uuid, subject_key, level, granted_by, granted_at, expires_at FROM grants
			 WHERE entity_type='space' AND entity_id=$1::uuid ON CONFLICT (entity_type, entity_id, subject_key) DO NOTHING`,
		`UPDATE spaces SET open_to_all = open_to_all OR (SELECT open_to_all FROM spaces WHERE id=$1::uuid) WHERE id=$2::uuid`,
		`UPDATE spaces SET deleted_at=now(), updated_at=now(), is_department=false WHERE id=$1::uuid AND $2::uuid IS NOT NULL`,
		`INSERT INTO space_moves (old_id, new_id) VALUES ($1::uuid, $2::uuid) ON CONFLICT (old_id) DO UPDATE SET new_id=EXCLUDED.new_id`,
	} {
		if _, err := r.tx.Exec(r.ctx, q, loser, keeper); err != nil {
			return fmt.Errorf("orgreshape: merge %s into %s: %w", loser, keeper, err)
		}
	}
	return audit.Record(r.ctx, r.tx, audit.Entry{OrgID: r.o.OrgID, ActorID: r.o.ActorID, Action: "space.merge", EntityType: string(core.EntitySpace), EntityID: loser,
		After: map[string]any{"into": keeper}})
}

// place puts src inside dst, merging into a space of the same name already there. It does nothing when src is already in place.
func (r *run) place(src, dst, label string) error {
	if src == "" || dst == "" {
		return nil
	}
	cur, err := r.parentOf(src)
	if err != nil {
		return err
	}
	if cur == dst {
		return nil
	}
	var name string
	if err := r.tx.QueryRow(r.ctx, `SELECT name FROM spaces WHERE id=$1::uuid`, src).Scan(&name); err != nil {
		return err
	}
	if twin, err := r.child(dst, name); err != nil {
		return err
	} else if twin != "" && twin != src {
		r.say("%s: merged into the %q already there", label, name)
		return r.merge(src, twin, 0)
	}
	if _, err := r.tx.Exec(r.ctx, `UPDATE spaces SET parent_id=$2::uuid, updated_at=now() WHERE id=$1::uuid`, src, dst); err != nil {
		return fmt.Errorf("orgreshape: move %s: %w", label, err)
	}
	r.say("%s: moved", label)
	return audit.Record(r.ctx, r.tx, audit.Entry{OrgID: r.o.OrgID, ActorID: r.o.ActorID, Action: "space.move", EntityType: string(core.EntitySpace), EntityID: src,
		After: map[string]any{"parent": dst, "name": name}})
}

// archiveTree soft-deletes every document and space under id, as every delete in Hearth does, with an audit row each. Restorable.
func (r *run) archiveTree(id, label string) error {
	rows, err := r.tx.Query(r.ctx, subtree+` SELECT d.id::text, d.kind, d.title FROM documents d JOIN st ON st.id=d.space_id WHERE d.deleted_at IS NULL`, id)
	if err != nil {
		return err
	}
	type doc struct{ id, kind, title string }
	var ds []doc
	for rows.Next() {
		var d doc
		if err := rows.Scan(&d.id, &d.kind, &d.title); err != nil {
			rows.Close()
			return err
		}
		ds = append(ds, d)
	}
	rows.Close()
	for _, d := range ds {
		if _, err := r.tx.Exec(r.ctx, `UPDATE documents SET deleted_at=now() WHERE id=$1::uuid AND deleted_at IS NULL`, d.id); err != nil {
			return err
		}
		if err := audit.Record(r.ctx, r.tx, audit.Entry{OrgID: r.o.OrgID, ActorID: r.o.ActorID, Action: audit.ActionDocumentDelete, EntityType: "document", EntityID: d.id,
			Before: map[string]any{"kind": d.kind, "title": d.title, "archived_with_space": id}}); err != nil {
			return err
		}
	}
	srows, err := r.tx.Query(r.ctx, subtree+` SELECT s.id::text, s.name, s.kind FROM spaces s JOIN st ON st.id=s.id`, id)
	if err != nil {
		return err
	}
	type sp struct{ id, name, kind string }
	var ss []sp
	for srows.Next() {
		var s sp
		if err := srows.Scan(&s.id, &s.name, &s.kind); err != nil {
			srows.Close()
			return err
		}
		ss = append(ss, s)
	}
	srows.Close()
	for _, s := range ss {
		if _, err := r.tx.Exec(r.ctx, `UPDATE spaces SET deleted_at=now(), updated_at=now() WHERE id=$1::uuid AND deleted_at IS NULL`, s.id); err != nil {
			return err
		}
		if err := audit.Record(r.ctx, r.tx, audit.Entry{OrgID: r.o.OrgID, ActorID: r.o.ActorID, Action: audit.ActionSpaceDelete, EntityType: string(core.EntitySpace), EntityID: s.id,
			Before: map[string]any{"name": s.name, "kind": s.kind, "archived": true}}); err != nil {
			return err
		}
	}
	r.say("%s: archived %d spaces and %d documents", label, len(ss), len(ds))
	return nil
}

// ---------------------------------------------------------------------------
// the steps

// foldDuplicates folds Ops into Operations, which is the same department filed twice. (The Engineering, Operations, Sales and Tutorial
// folders that look like duplicates belong to a personal playground organisation, not the company, and are left alone.)
func (r *run) foldDuplicates() error {
	ops, err := r.root("Ops")
	if err != nil {
		return err
	}
	operations, err := r.root("Operations")
	if err != nil {
		return err
	}
	if ops != "" && operations != "" && ops != operations {
		r.say("Ops: folded into Operations")
		return r.merge(ops, operations, 0)
	}
	return nil
}

func (r *run) archive() error {
	names := []string{"Ember Scrum Managment", "Ember Scrum Management", "Team Space"}
	if r.o.ArchiveKnowledgeBase {
		names = append(names, "Knowledge base")
	}
	for _, nm := range names {
		id, err := r.root(nm)
		if err != nil {
			return err
		}
		if id != "" {
			if err := r.archiveTree(id, nm); err != nil {
				return err
			}
		}
	}
	hm, err := r.rootsLike("HMCP")
	if err != nil {
		return err
	}
	for _, id := range hm {
		if err := r.archiveTree(id, "HMCP test space"); err != nil {
			return err
		}
	}
	return nil
}

// ensure finds a live root by name or makes it.
func (r *run) ensureRoot(name, kind string) (string, error) {
	id, err := r.root(name)
	if err != nil || id != "" {
		return id, err
	}
	id, err = r.one(`INSERT INTO spaces (id, org_id, name, kind, created_by) VALUES (gen_random_uuid(), $1, $2, $3, $4) RETURNING id::text`, r.o.OrgID, name, kind, r.o.ActorID)
	if err != nil {
		return "", err
	}
	r.say("%s: made", name)
	return id, nil
}

func (r *run) setDept(id string, on bool, seesSubs bool) error {
	_, err := r.tx.Exec(r.ctx, `UPDATE spaces SET is_department=$2, members_see_subs=$3 WHERE id=$1::uuid AND (is_department IS DISTINCT FROM $2 OR members_see_subs IS DISTINCT FROM $3)`, id, on, seesSubs)
	return err
}

// build makes Executive and files the people who run the company under it.
func (r *run) build() error {
	had, err := r.root("Executive")
	if err != nil {
		return err
	}
	exec, err := r.ensureRoot("Executive", "area")
	if err != nil {
		return err
	}
	if had == "" {
		// First in the list, above the departments that sort by name.
		if _, err := r.tx.Exec(r.ctx, `UPDATE spaces SET position=-1 WHERE id=$1::uuid`, exec); err != nil {
			return err
		}
	}
	if err := r.setDept(exec, true, true); err != nil {
		return err
	}
	for _, p := range r.o.Executives {
		if _, err := r.tx.Exec(r.ctx, `INSERT INTO principal_departments (org_id, principal_id, space_id) VALUES ($1,$2::uuid,$3::uuid) ON CONFLICT DO NOTHING`, r.o.OrgID, p, exec); err != nil {
			return err
		}
	}
	return nil
}

// moves does every re-parenting.
func (r *run) moves() error {
	exec, err := r.root("Executive")
	if err != nil || exec == "" {
		return err
	}
	for i, name := range []string{"Finance", "Operations", "HR"} {
		id, err := r.root(name)
		if err != nil {
			return err
		}
		if err := r.place(id, exec, name+" into Executive"); err != nil {
			return err
		}
		if cid, _ := r.child(exec, name); cid != "" {
			if _, err := r.tx.Exec(r.ctx, `UPDATE spaces SET position=$2 WHERE id=$1::uuid`, cid, i); err != nil {
				return err
			}
		}
	}
	fin, _ := r.child(exec, "Finance")
	ops, _ := r.child(exec, "Operations")
	hr, _ := r.child(exec, "HR")
	sales, err := r.root("Sales")
	if err != nil {
		return err
	}
	for _, m := range []struct{ name, dst string }{{"Customer Requests", ops}, {"Sales Pipeline", sales}, {"Marketing", sales}, {"Yessid", hr}} {
		id, err := r.root(m.name)
		if err != nil {
			return err
		}
		if err := r.place(id, m.dst, m.name); err != nil {
			return err
		}
	}
	if ops != "" {
		for _, m := range []struct{ name, dst string }{{"Finance Projects", fin}, {"Training", hr}} {
			id, err := r.child(ops, m.name)
			if err != nil {
				return err
			}
			if err := r.place(id, m.dst, m.name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *run) executiveID() (string, error) { return r.root("Executive") }

func (r *run) channels() error {
	// Departments, and the sections that have a channel of their own. Daily reports and the Yessid area have none.
	for _, name := range []string{"Executive", "Engineering", "Sales"} {
		id, err := r.root(name)
		if err != nil {
			return err
		}
		if id != "" {
			if err := r.setDept(id, true, name == "Executive"); err != nil {
				return err
			}
		}
	}
	exec, err := r.executiveID()
	if err != nil || exec == "" {
		return err
	}
	for _, name := range []string{"Finance", "Operations", "HR"} {
		id, err := r.child(exec, name)
		if err != nil {
			return err
		}
		if id != "" {
			if err := r.setDept(id, true, false); err != nil {
				return err
			}
		}
	}
	type sec struct{ parent, name string }
	ops, _ := r.child(exec, "Operations")
	eng, _ := r.root("Engineering")
	sales, _ := r.root("Sales")
	for _, s := range []sec{{ops, "Customer Requests"}, {eng, "Red Team"}, {eng, "White Team"}, {sales, "Marketing"}} {
		if s.parent == "" {
			continue
		}
		id, err := r.child(s.parent, s.name)
		if err != nil {
			return err
		}
		if id != "" {
			if err := r.setDept(id, true, false); err != nil {
				return err
			}
		}
	}
	return nil
}

// executivesSeeAll gives the executives a grant on everything in Executive, spaces and documents, as GrantSpace does, so they see all of
// it whether or not they hold super admin.
func (r *run) executivesSeeAll() error {
	exec, err := r.executiveID()
	if err != nil || exec == "" {
		return err
	}
	for _, p := range r.o.Executives {
		key := core.Subject{Kind: core.SubjectPrincipal, ID: p}.Key()
		if _, err := r.tx.Exec(r.ctx, subtree+`
			INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by)
			SELECT gen_random_uuid(), $2, 'space', st.id, $3, 'edit', $4 FROM st
			ON CONFLICT (entity_type, entity_id, subject_key) DO NOTHING`, exec, r.o.OrgID, key, r.o.ActorID); err != nil {
			return err
		}
		if _, err := r.tx.Exec(r.ctx, subtree+`
			INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by)
			SELECT gen_random_uuid(), $2, 'document', d.id, $3, 'edit', $4 FROM documents d JOIN st ON st.id=d.space_id WHERE d.deleted_at IS NULL
			ON CONFLICT (entity_type, entity_id, subject_key) DO NOTHING`, exec, r.o.OrgID, key, r.o.ActorID); err != nil {
			return err
		}
	}
	return nil
}

// Problem is one thing Verify found wrong.
type Problem string

// Verify checks the organisation is in the shape Run leaves, and that nothing was lost.
func Verify(ctx context.Context, db *pgxpool.Pool, orgID string, kbArchived bool) ([]Problem, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	r := &run{ctx: ctx, tx: tx, o: Options{OrgID: orgID}, rep: &Report{}}
	var out []Problem
	bad := func(f string, a ...any) { out = append(out, Problem(fmt.Sprintf(f, a...))) }

	exec, err := r.root("Executive")
	if err != nil {
		return nil, err
	}
	if exec == "" {
		bad("there is no Executive")
	}
	for _, p := range [][2]string{{"Finance", ""}, {"Operations", ""}, {"HR", ""}} {
		if exec == "" {
			break
		}
		if id, _ := r.child(exec, p[0]); id == "" {
			bad("%s is not inside Executive", p[0])
		}
	}
	for _, name := range []string{"Finance", "Operations", "HR", "Marketing", "Sales Pipeline", "Customer Requests", "Ops", "Ember Scrum Managment", "Team Space", "Yessid"} {
		if id, _ := r.root(name); id != "" {
			bad("%s is still a top-level space", name)
		}
	}
	if kbArchived {
		if id, _ := r.root("Knowledge base"); id != "" {
			bad("Knowledge base is still a top-level space")
		}
	}
	if sales, _ := r.root("Sales"); sales != "" {
		for _, c := range []string{"Marketing", "Sales Pipeline"} {
			if id, _ := r.child(sales, c); id == "" {
				bad("%s is not inside Sales", c)
			}
		}
	} else {
		bad("there is no Sales")
	}
	if exec != "" {
		if hr, _ := r.child(exec, "HR"); hr != "" {
			if id, _ := r.child(hr, "Yessid"); id == "" {
				bad("Yessid is not inside Executive > HR")
			}
			if id, _ := r.child(hr, "Training"); id == "" {
				bad("Training is not inside Executive > HR")
			}
		}
		if fin, _ := r.child(exec, "Finance"); fin != "" {
			if id, _ := r.child(fin, "Finance Projects"); id == "" {
				bad("Finance Projects is not inside Executive > Finance")
			}
		}
		if ops, _ := r.child(exec, "Operations"); ops != "" {
			if id, _ := r.child(ops, "Customer Requests"); id == "" {
				bad("Customer Requests is not inside Executive > Operations")
			}
		}
	}
	// no two live top-level spaces share a name
	rows, err := tx.Query(ctx, `SELECT `+n("name")+`, count(*) FROM spaces WHERE org_id=$1 AND parent_id IS NULL AND deleted_at IS NULL GROUP BY 1 HAVING count(*) > 1`, orgID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var nm string
		var c int
		_ = rows.Scan(&nm, &c)
		bad("%d top-level spaces are called %q", c, nm)
	}
	rows.Close()
	// every live document sits in a live space, and no live space hangs under an archived one
	var orphans, hanging int
	if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM documents d JOIN spaces s ON s.id=d.space_id WHERE d.org_id=$1 AND d.deleted_at IS NULL AND s.deleted_at IS NOT NULL),
		(SELECT count(*) FROM spaces c JOIN spaces p ON p.id=c.parent_id WHERE c.org_id=$1 AND c.deleted_at IS NULL AND p.deleted_at IS NOT NULL)`, orgID).Scan(&orphans, &hanging); err != nil {
		return nil, err
	}
	if orphans > 0 {
		bad("%d live documents sit in an archived space", orphans)
	}
	if hanging > 0 {
		bad("%d live spaces sit under an archived one", hanging)
	}
	// nothing lost: the totals the run recorded are what is here
	var before, after Totals
	var b, a []byte
	err = tx.QueryRow(ctx, `SELECT before, after FROM audit_log WHERE org_id=$1 AND action='org.reshape' ORDER BY id DESC LIMIT 1`, orgID).Scan(&b, &a)
	if err == nil {
		_ = json.Unmarshal(b, &before)
		_ = json.Unmarshal(a, &after)
		now, err := r.totals()
		if err != nil {
			return nil, err
		}
		if before.Documents != after.Documents || before.Versions != after.Versions || before.Comments != after.Comments {
			bad("the run recorded a change in documents, versions or comments: before %+v, after %+v", before, after)
		}
		if now.Documents < after.Documents || now.Versions < after.Versions || now.Comments < after.Comments {
			bad("something recorded at the run is gone now: now %+v, after %+v", now, after)
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}
