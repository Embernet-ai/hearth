package main

// Bringing ClickUp's customer data into the CRM, sites and docs.
//
//	hearthctl clickup-crm snapshot            read ClickUp and save the read
//	hearthctl clickup-crm plan                compare a saved read with Hearth, write nothing
//	hearthctl clickup-crm apply               write what is missing, then compare again
//
// snapshot only reads. plan and apply work from the saved read, so ClickUp is
// asked once. The token comes from CLICKUP_TOKEN, which a Job fills from a
// secret; nothing here prints it. What counts as a company, a contact, a deal,
// a site or a doc is in internal/importer/clickup/crmplan.go.

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/channels"
	"github.com/Embernet-ai/hearth/internal/core"
	"github.com/Embernet-ai/hearth/internal/crm"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/files"
	"github.com/Embernet-ai/hearth/internal/importer/clickup"
	"github.com/Embernet-ai/hearth/internal/plant"
	"github.com/Embernet-ai/hearth/internal/platform/blob"
)

func runClickUpCRM(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("clickup-crm needs snapshot, plan, apply, docs-owners or doc-pages")
	}
	sub, rest := args[0], args[1:]
	fs := flag.NewFlagSet("clickup-crm "+sub, flag.ExitOnError)
	token := envFlag(fs, "token", "CLICKUP_TOKEN", "ClickUp token, or CLICKUP_TOKEN")
	key := fs.String("snapshot-key", "", "object store key of a saved read (plan, apply), or where to save one (snapshot)")
	fallbackEmail := fs.String("fallback", "yessid@fireballz.ai", "who owns a record whose ClickUp person has no account here")
	gapKey := fs.String("gap-snapshot-key", "", "apply: key of a clickup-gap snapshot, whose comments and attachments are carried onto the contacts brought from Imported Contacts")
	showAll := fs.Bool("verbose", false, "plan: list every company, contact and deal")
	dryRun := fs.Bool("dry-run", false, "doc-pages: compare and report, write nothing")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	logf := func(format string, a ...any) {
		fmt.Printf("%s  %s\n", time.Now().UTC().Format("15:04:05"), fmt.Sprintf(format, a...))
	}
	pools, store, err := open(ctx, "", "")
	if err != nil {
		return err
	}
	defer pools.Close()

	switch sub {
	case "snapshot":
		if strings.TrimSpace(*token) == "" {
			return errors.New("a ClickUp token is required: CLICKUP_TOKEN")
		}
		c := clickup.NewClient(*token)
		c.Archived = true
		c.MinInterval = 400 * time.Millisecond
		snap, err := clickup.TakeCRMSnapshot(ctx, c, logf)
		if err != nil {
			return err
		}
		k := *key
		if k == "" {
			k = "imports/clickup-crm-snapshot-" + snap.TakenAt.Format("20060102-150405") + ".json.gz"
		}
		if err := putGz(ctx, store, k, snap); err != nil {
			return err
		}
		logf("snapshot saved as %s", k)
		fmt.Printf("SNAPSHOT_KEY=%s\n", k)
		return planAndPrint(ctx, pools.Web, snap, *fallbackEmail, *showAll)

	case "docs-owners":
		if strings.TrimSpace(*token) == "" {
			return errors.New("a ClickUp token is required: CLICKUP_TOKEN")
		}
		org, owner, err := soleOwnerPool(ctx, pools.Web)
		if err != nil {
			return err
		}
		return docOwners(ctx, pools.Web, org, owner, clickup.NewClient(*token), *fallbackEmail, logf)

	case "doc-pages":
		// Brings the pages the first import dropped into the docs Hearth already has, by their ClickUp ref.
		if strings.TrimSpace(*token) == "" {
			return errors.New("a ClickUp token is required: CLICKUP_TOKEN")
		}
		org, owner, err := soleOwnerPool(ctx, pools.Web)
		if err != nil {
			return err
		}
		az := authz.New(pools.Web)
		actor, err := az.SubjectsFor(ctx, org, owner)
		if err != nil {
			return err
		}
		c := clickup.NewClient(*token)
		c.MinInterval = 400 * time.Millisecond
		rep, err := docPagesPass(ctx, pools.Web, org, owner, actor, c, gapFiles{files: files.New(pools.Web, store), docs: docs.New(pools.Web, az), actor: actor}, *dryRun, logf)
		fmt.Print(rep.String())
		return err

	case "plan", "apply":
		if *key == "" {
			return errors.New(sub + " needs -snapshot-key")
		}
		var snap clickup.CRMSnapshot
		if err := getGz(ctx, store, *key, &snap); err != nil {
			return err
		}
		if sub == "plan" {
			return planAndPrint(ctx, pools.Web, &snap, *fallbackEmail, *showAll)
		}
		var gap *clickup.Snapshot
		if *gapKey != "" {
			g, err := getSnapshot(ctx, store, *gapKey)
			if err != nil {
				return err
			}
			gap = g
		}
		if err := applyCRM(ctx, pools.Web, &snap, gap, *fallbackEmail, logf); err != nil {
			return err
		}
		fmt.Println("\nAFTER")
		return planAndPrint(ctx, pools.Web, &snap, *fallbackEmail, false)
	}
	return fmt.Errorf("clickup-crm: %q is not snapshot, plan, apply or docs-owners", sub)
}

func putGz(ctx context.Context, st *blob.Store, key string, v any) error {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if err := json.NewEncoder(zw).Encode(v); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	_, err := st.Put(ctx, key, bytes.NewReader(buf.Bytes()), int64(buf.Len()), "application/gzip")
	return err
}

func getGz(ctx context.Context, st *blob.Store, key string, into any) error {
	rc, err := st.Get(ctx, key)
	if err != nil {
		return fmt.Errorf("read %s: %w", key, err)
	}
	defer rc.Close()
	zr, err := gzip.NewReader(rc)
	if err != nil {
		return err
	}
	return json.NewDecoder(zr).Decode(into)
}

// ---------------------------------------------------------------------------
// What Hearth holds
// ---------------------------------------------------------------------------

func loadCRMState(ctx context.Context, db *pgxpool.Pool, org string) (*clickup.CRMState, error) {
	st := &clickup.CRMState{
		DealsAt: map[string]map[string]string{}, SitesAt: map[string][]string{}, Refs: map[string]string{},
		TaskDocs: map[string]string{}, DocRefs: map[string]string{}, People: map[string]string{},
		Links: map[string]bool{}, SpaceByPath: map[string]string{}, Properties: map[string]bool{},
	}
	rows, err := db.Query(ctx, `
		SELECT c.id::text, c.name, c.domain, c.kind,
		       (SELECT count(*) FROM contacts x WHERE x.company_id = c.id AND x.deleted_at IS NULL),
		       (SELECT count(*) FROM deals x WHERE x.company_id = c.id AND x.deleted_at IS NULL),
		       (SELECT count(*) FROM company_sites x WHERE x.company_id = c.id AND x.deleted_at IS NULL)
		  FROM companies c WHERE c.org_id = $1 AND c.deleted_at IS NULL`, org)
	if err != nil {
		return nil, fmt.Errorf("companies: %w", err)
	}
	for rows.Next() {
		var c clickup.HearthCompany
		if err := rows.Scan(&c.ID, &c.Name, &c.Domain, &c.Kind, &c.Contacts, &c.Deals, &c.Sites); err != nil {
			rows.Close()
			return nil, err
		}
		st.Companies = append(st.Companies, c)
	}
	rows.Close()

	rows, err = db.Query(ctx, `SELECT id::text, name, email, coalesce(company_id::text,'') FROM contacts WHERE org_id = $1 AND deleted_at IS NULL`, org)
	if err != nil {
		return nil, fmt.Errorf("contacts: %w", err)
	}
	for rows.Next() {
		var c clickup.HearthContact
		if err := rows.Scan(&c.ID, &c.Name, &c.Email, &c.CompanyID); err != nil {
			rows.Close()
			return nil, err
		}
		st.Contacts = append(st.Contacts, c)
	}
	rows.Close()

	rows, err = db.Query(ctx, `SELECT company_id::text, id::text, name FROM deals WHERE org_id = $1 AND deleted_at IS NULL AND company_id IS NOT NULL`, org)
	if err != nil {
		return nil, fmt.Errorf("deals: %w", err)
	}
	for rows.Next() {
		var cid, id, name string
		if err := rows.Scan(&cid, &id, &name); err != nil {
			rows.Close()
			return nil, err
		}
		if st.DealsAt[cid] == nil {
			st.DealsAt[cid] = map[string]string{}
		}
		st.DealsAt[cid][clickup.Squash(name)] = id
	}
	rows.Close()

	rows, err = db.Query(ctx, `SELECT source, external_id, entity_id::text FROM external_refs
		WHERE org_id = $1 AND (source = $2 OR (source = 'clickup' AND entity_type = 'document'
		  AND external_id NOT LIKE 'comment:%' AND external_id NOT LIKE 'attachment:%'))`, org, clickup.CRMSource)
	if err != nil {
		return nil, fmt.Errorf("refs: %w", err)
	}
	for rows.Next() {
		var src, ext, id string
		if err := rows.Scan(&src, &ext, &id); err != nil {
			rows.Close()
			return nil, err
		}
		switch {
		case src == clickup.CRMSource:
			st.Refs[ext] = id
		case strings.Contains(ext, "-"):
			st.DocRefs[ext] = id
		default:
			st.TaskDocs[ext] = id
		}
	}
	rows.Close()

	rows, err = db.Query(ctx, `
		SELECT p.id::text, coalesce(p.display_name,''), coalesce(u.email::text, l.email::text, '')
		  FROM principals p
		  LEFT JOIN user_identities u ON u.principal_id = p.id
		  LEFT JOIN local_credentials l ON l.principal_id = p.id
		 WHERE p.org_id = $1 AND p.kind = 'user' AND p.status = 'active'
		 ORDER BY (p.source = 'scim') DESC, p.created_at`, org)
	if err != nil {
		return nil, fmt.Errorf("people: %w", err)
	}
	for rows.Next() {
		var id, name, email string
		if err := rows.Scan(&id, &name, &email); err != nil {
			rows.Close()
			return nil, err
		}
		for _, k := range []string{strings.ToLower(strings.TrimSpace(email)), strings.ToLower(strings.TrimSpace(name))} {
			if k != "" {
				if _, taken := st.People[k]; !taken {
					st.People[k] = id
				}
			}
		}
	}
	rows.Close()

	rows, err = db.Query(ctx, `SELECT company_id::text, lower(btrim(name)) FROM company_sites WHERE org_id = $1 AND deleted_at IS NULL`, org)
	if err != nil {
		return nil, fmt.Errorf("sites: %w", err)
	}
	for rows.Next() {
		var cid, n string
		if err := rows.Scan(&cid, &n); err != nil {
			rows.Close()
			return nil, err
		}
		st.SitesAt[cid] = append(st.SitesAt[cid], n)
	}
	rows.Close()

	rows, err = db.Query(ctx, `SELECT from_type, from_id::text, to_type, to_id::text, kind FROM entity_links
		WHERE org_id = $1 AND kind IN ('crm-source','service')`, org)
	if err != nil {
		return nil, fmt.Errorf("links: %w", err)
	}
	for rows.Next() {
		var a, b, c, d, k string
		if err := rows.Scan(&a, &b, &c, &d, &k); err != nil {
			rows.Close()
			return nil, err
		}
		st.Links[a+":"+b+">"+c+":"+d+">"+k] = true
	}
	rows.Close()

	rows, err = db.Query(ctx, `
		WITH RECURSIVE t AS (
		    SELECT id, lower(btrim(name)) AS path FROM spaces WHERE org_id = $1 AND parent_id IS NULL
		  UNION ALL
		    SELECT c.id, t.path || '/' || lower(btrim(c.name)) FROM spaces c JOIN t ON c.parent_id = t.id)
		SELECT path, id::text FROM t ORDER BY length(path) - length(replace(path, '/', ''))`, org)
	if err != nil {
		return nil, fmt.Errorf("spaces: %w", err)
	}
	for rows.Next() {
		var p, id string
		if err := rows.Scan(&p, &id); err != nil {
			rows.Close()
			return nil, err
		}
		// The tree can hang ClickUp's top space under a department ("engineering/white team service/cast nylon"),
		// so every path that ends the same way answers to the ClickUp path too, shallowest first.
		for _, sfx := range pathSuffixes(p) {
			if _, taken := st.SpaceByPath[sfx]; !taken {
				st.SpaceByPath[sfx] = id
			}
		}
	}
	rows.Close()

	rows, err = db.Query(ctx, `SELECT key::text FROM property_defs WHERE org_id = $1 AND key::text LIKE 'crm\_%'`, org)
	if err == nil {
		for rows.Next() {
			var k string
			if rows.Scan(&k) == nil {
				st.Properties[k] = true
			}
		}
		rows.Close()
	}
	return st, nil
}

// pathSuffixes lists a space path and each path left when its leading levels are dropped, longest first.
func pathSuffixes(p string) []string {
	parts := strings.Split(p, "/")
	out := make([]string, 0, len(parts))
	for i := range parts {
		out = append(out, strings.Join(parts[i:], "/"))
	}
	return out
}

func fallbackPrincipal(ctx context.Context, db *pgxpool.Pool, org, email string) (string, error) {
	var id string
	err := db.QueryRow(ctx, `
		SELECT p.id::text FROM principals p
		  LEFT JOIN user_identities u ON u.principal_id = p.id
		  LEFT JOIN local_credentials l ON l.principal_id = p.id
		 WHERE p.org_id = $1 AND p.status = 'active'
		   AND lower(COALESCE(u.email::text, l.email::text)) = lower($2) LIMIT 1`, org, email).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("find %s: %w", email, err)
	}
	return id, nil
}

func planAndPrint(ctx context.Context, db *pgxpool.Pool, snap *clickup.CRMSnapshot, fallbackEmail string, verbose bool) error {
	org, _, err := soleOwnerPool(ctx, db)
	if err != nil {
		return err
	}
	_, err = planFor(ctx, db, org, snap, fallbackEmail, verbose, true)
	return err
}

// planFor plans for one organisation and, when show is set, prints the comparison.
func planFor(ctx context.Context, db *pgxpool.Pool, org string, snap *clickup.CRMSnapshot, fallbackEmail string, verbose, show bool) (*clickup.CRMPlan, error) {
	fb, err := fallbackPrincipal(ctx, db, org, fallbackEmail)
	if err != nil {
		return nil, err
	}
	st, err := loadCRMState(ctx, db, org)
	if err != nil {
		return nil, err
	}
	plan := clickup.Plan(snap, st, fb)
	if show {
		printPlan(plan, st, verbose)
	}
	return plan, nil
}

func printPlan(plan *clickup.CRMPlan, st *clickup.CRMState, verbose bool) {
	tally := plan.Tally()
	kinds := make([]string, 0, len(tally))
	for k := range tally {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	fmt.Println("\nCRM COMPARISON (planned, already in Hearth, missing)")
	for _, k := range kinds {
		c := tally[k]
		fmt.Printf("  %-12s planned %4d  present %4d  MISSING %4d\n", k, c.Total, c.Present, c.Total-c.Present)
	}
	l := plan.LinkTally(st)
	fmt.Printf("  %-12s planned %4d  present %4d  MISSING %4d\n", "links", l.Total, l.Present, l.Total-l.Present)
	if len(plan.Skipped) > 0 {
		fmt.Printf("  left as work (named no company): %d\n", len(plan.Skipped))
	}
	if !verbose {
		return
	}
	for _, c := range plan.Companies {
		m := "new"
		if c.Match != nil {
			m = c.How + " " + c.Match.Name
		}
		fmt.Printf("  company %-40s %-9s %s tasks=%d sites=%d\n", c.Name, c.Kind, m, len(c.Tasks), len(c.Sites))
	}
	for _, c := range plan.Contacts {
		fmt.Printf("  contact %-28s %s\n", c.Name, c.Email)
	}
	for _, d := range plan.Deals {
		fmt.Printf("  deal %-60s %s\n", d.Name, d.Stage)
	}
	for _, s := range plan.Skipped {
		fmt.Printf("  left as work: %s\n", s)
	}
}

// ---------------------------------------------------------------------------
// Writing
// ---------------------------------------------------------------------------

type crmApply struct {
	db    *pgxpool.Pool
	org   string
	actor core.Subjects
	me    string
	crm   *crm.Service
	chans *channels.Service
	docs  *docs.Service
	plant *plant.Service
	st    *clickup.CRMState
	logf  func(string, ...any)

	companyID map[string]string
	contactID map[string]string
	dealID    map[string]string
	spaces    map[string]string
	kinds     map[string]string
	gap       *clickup.Snapshot
	carried   struct{ comments, attachments int }
	defs      map[string]bool
	fails     int
}

func applyCRM(ctx context.Context, db *pgxpool.Pool, snap *clickup.CRMSnapshot, gap *clickup.Snapshot, fallbackEmail string, logf func(string, ...any)) error {
	org, owner, err := soleOwnerPool(ctx, db)
	if err != nil {
		return err
	}
	return applyCRMFor(ctx, db, org, owner, snap, gap, fallbackEmail, logf)
}

// applyCRMFor writes what is missing for one organisation, acting as its owner.
func applyCRMFor(ctx context.Context, db *pgxpool.Pool, org, owner string, snap *clickup.CRMSnapshot, gap *clickup.Snapshot, fallbackEmail string, logf func(string, ...any)) error {
	fb, err := fallbackPrincipal(ctx, db, org, fallbackEmail)
	if err != nil {
		return err
	}
	az := authz.New(db)
	actor, err := az.SubjectsFor(ctx, org, owner)
	if err != nil {
		return err
	}
	st, err := loadCRMState(ctx, db, org)
	if err != nil {
		return err
	}
	plan := clickup.Plan(snap, st, fb)
	a := &crmApply{db: db, org: org, actor: actor, me: owner, crm: crm.New(db, az), chans: channels.New(db, az), docs: docs.New(db, az),
		plant: plant.New(db, az), st: st, logf: logf,
		companyID: map[string]string{}, contactID: map[string]string{}, dealID: map[string]string{},
		spaces: map[string]string{}, defs: map[string]bool{}}
	for k := range st.Properties {
		a.defs[k] = true
	}

	a.kinds = plan.Kinds
	a.gap = gap
	a.companies(ctx, plan)
	a.contacts(ctx, plan)
	a.deals(ctx, plan)
	a.links(ctx, plan)
	a.docsIn(ctx, snap, plan)
	a.chat(ctx, plan)
	logf("done, %d failures", a.fails)
	if a.fails > 0 {
		return fmt.Errorf("%d writes failed", a.fails)
	}
	return nil
}

func (a *crmApply) fail(format string, args ...any) {
	a.fails++
	a.logf("FAILED "+format, args...)
}

func (a *crmApply) ref(ctx context.Context, ext, typ, id string) {
	if _, err := a.db.Exec(ctx, `INSERT INTO external_refs (org_id, source, external_id, entity_type, entity_id)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (org_id, source, external_id) DO UPDATE SET entity_id = EXCLUDED.entity_id, updated_at = now()`,
		a.org, clickup.CRMSource, ext, typ, id); err != nil {
		a.fail("record %s: %v", ext, err)
	}
}

func (a *crmApply) link(ctx context.Context, ft core.EntityType, fid string, tt core.EntityType, tid, kind string) {
	if _, err := a.db.Exec(ctx, `INSERT INTO entity_links (id, org_id, from_type, from_id, to_type, to_id, kind, created_by)
		VALUES (gen_random_uuid(), $1,$2,$3,$4,$5,$6,$7) ON CONFLICT (from_type, from_id, to_type, to_id, kind) DO NOTHING`,
		a.org, string(ft), fid, string(tt), tid, kind, a.me); err != nil {
		a.fail("link %s: %v", kind, err)
	}
}

func (a *crmApply) props(ctx context.Context, kind core.EntityType, id string, fields map[string]string, additive bool) {
	if len(fields) == 0 {
		return
	}
	have := map[string]bool{}
	if additive {
		if cur, err := a.crm.PropertiesFor(ctx, a.org, a.actor, core.Ref{Type: kind, ID: id}); err == nil {
			for _, p := range cur {
				if p.Text != "" {
					have[p.Key] = true
				}
			}
		}
	}
	values := map[string]any{}
	names := make([]string, 0, len(fields))
	for n := range fields {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		key := clickup.PropKey(n)
		stored := "crm_" + string(kind) + "_" + key
		if !a.defs[stored] {
			if _, err := a.crm.SaveProperty(ctx, a.org, a.actor, crm.PropertyInput{Kind: kind, Key: key, Label: n, DataType: crm.PropText}); err != nil && !errors.Is(err, crm.ErrDuplicate) {
				a.fail("define field %s: %v", n, err)
				continue
			}
			a.defs[stored] = true
		}
		if have[key] {
			continue
		}
		values[key] = fields[n]
	}
	if err := a.crm.SetProperties(ctx, a.org, a.actor, core.Ref{Type: kind, ID: id}, values); err != nil {
		a.fail("set fields on %s %s: %v", kind, id, err)
	}
}

func (a *crmApply) companies(ctx context.Context, plan *clickup.CRMPlan) {
	for _, c := range plan.Companies {
		var id string
		if ref := a.st.Refs["company:"+c.Key]; ref != "" {
			id = ref
		} else if c.Match != nil {
			id = c.Match.ID
			a.ref(ctx, "company:"+c.Key, "company", id)
			a.props(ctx, core.EntityCompany, id, c.Props, true)
		} else {
			notes := strings.TrimSpace(c.Notes)
			if notes != "" {
				notes += "\n\n"
			}
			notes += "Brought from ClickUp."
			made, err := a.crm.CreateCompany(ctx, a.org, a.actor, crm.Company{Name: c.Name, Domain: c.Domain, Kind: c.Kind, Notes: notes})
			if errors.Is(err, crm.ErrDuplicate) && c.Domain != "" {
				made, err = a.crm.CreateCompany(ctx, a.org, a.actor, crm.Company{Name: c.Name, Kind: c.Kind, Notes: notes})
			}
			if err != nil {
				a.fail("company %s: %v", c.Name, err)
				continue
			}
			id = made.ID
			if err := a.crm.Share(ctx, a.org, a.actor, made.Ref()); err != nil {
				a.fail("share company %s: %v", c.Name, err)
			}
			if len(c.Types) > 0 {
				types := c.Types
				if err := a.crm.SetCompanyLabels(ctx, a.org, a.actor, id, &types, nil); err != nil {
					a.fail("label company %s: %v", c.Name, err)
				}
			}
			if c.Owner != "" {
				if err := a.crm.SetOwner(ctx, a.org, a.actor, made.Ref(), c.Owner); err != nil {
					a.fail("owner of company %s: %v", c.Name, err)
				}
			}
			a.props(ctx, core.EntityCompany, id, c.Props, false)
			a.ref(ctx, "company:"+c.Key, "company", id)
			a.logf("company %s", c.Name)
		}
		a.companyID[c.Key] = id
		for _, s := range c.Sites {
			if a.st.Refs["site:"+c.Key+":"+s.Key] != "" {
				continue
			}
			site, err := a.crm.SaveSite(ctx, a.org, a.actor, crm.Site{CompanyID: id, Name: s.Name, Kind: s.Kind,
				Location: s.Location, EquipmentNotes: s.Equipment, Notes: s.Notes})
			switch {
			case err == nil:
				a.ref(ctx, "site:"+c.Key+":"+s.Key, "site", site.ID)
			case errors.Is(err, crm.ErrDuplicate):
				var sid string
				_ = a.db.QueryRow(ctx, `SELECT id::text FROM company_sites WHERE company_id=$1 AND lower(btrim(name))=lower(btrim($2)) AND deleted_at IS NULL`, id, s.Name).Scan(&sid)
				a.ref(ctx, "site:"+c.Key+":"+s.Key, "site", sid)
			default:
				a.fail("site %s: %v", s.Name, err)
			}
		}
		for _, path := range c.Service {
			if sp := a.space(ctx, path); sp != "" {
				a.link(ctx, core.EntityCompany, id, core.EntitySpace, sp, crm.ServiceLinkKind)
			}
		}
	}
}

// space finds or makes a space by its path of names from the top, the same way
// the first import mirrored ClickUp: the top by name wherever it was filed, and
// each level under it by its parent.
func (a *crmApply) space(ctx context.Context, path []string) string {
	if len(path) == 0 {
		return ""
	}
	key := strings.ToLower(strings.Join(path, "/"))
	if id, ok := a.spaces[key]; ok {
		return id
	}
	var parent *string
	top, err := a.plant.FindSpaceByName(ctx, a.org, path[0])
	if err != nil {
		a.fail("find space %s: %v", path[0], err)
		return ""
	}
	if top == "" {
		sp, err := a.plant.CreateSpace(ctx, a.org, a.actor, path[0], "area", nil)
		if err != nil {
			a.fail("make space %s: %v", path[0], err)
			return ""
		}
		top = sp.ID
	}
	id := top
	parent = &id
	for i := 1; i < len(path); i++ {
		kind := a.kinds[strings.ToLower(strings.Join(path[:i+1], "/"))]
		if kind == "" {
			kind = "folder"
		}
		sp, err := a.plant.CreateSpace(ctx, a.org, a.actor, path[i], kind, parent)
		if err != nil {
			a.fail("make space %s: %v", strings.Join(path[:i+1], "/"), err)
			return ""
		}
		next := sp.ID
		parent = &next
		id = next
	}
	a.spaces[key] = id
	return id
}

func (a *crmApply) companyEntity(key string) string {
	if id := a.companyID[key]; id != "" {
		return id
	}
	return a.st.Refs["company:"+key]
}

func (a *crmApply) contacts(ctx context.Context, plan *clickup.CRMPlan) {
	for _, c := range plan.Contacts {
		var id string
		if ref := a.st.Refs["contact:"+c.Key]; ref != "" {
			id = ref
		} else if c.Match != nil {
			id = c.Match.ID
			a.ref(ctx, "contact:"+c.Key, "contact", id)
			a.props(ctx, core.EntityContact, id, c.Props, true)
		} else {
			in := crm.Contact{Name: c.Name, Email: c.Email, Phone: c.Phone, Title: c.Title, Notes: strings.TrimSpace(c.Notes)}
			if cid := a.companyEntity(c.CompanyKey); cid != "" {
				in.CompanyID = &cid
			}
			made, err := a.crm.CreateContact(ctx, a.org, a.actor, in)
			if err != nil {
				a.fail("contact %s: %v", c.Name, err)
				continue
			}
			id = made.ID
			if err := a.crm.Share(ctx, a.org, a.actor, made.Ref()); err != nil {
				a.fail("share contact %s: %v", c.Name, err)
			}
			if c.Owner != "" {
				if err := a.crm.SetOwner(ctx, a.org, a.actor, made.Ref(), c.Owner); err != nil {
					a.fail("owner of contact %s: %v", c.Name, err)
				}
			}
			a.props(ctx, core.EntityContact, id, c.Props, false)
			a.ref(ctx, "contact:"+c.Key, "contact", id)
			a.logf("contact %s", c.Name)
		}
		a.contactID[c.Key] = id
		if c.Imported {
			a.contactExtras(ctx, c, id)
		}
	}
	if a.gap != nil {
		a.logf("imported contacts: %d comments carried, %d attachments found on their tasks (a Hearth contact holds no files)", a.carried.comments, a.carried.attachments)
	}
}

func (a *crmApply) deals(ctx context.Context, plan *clickup.CRMPlan) {
	for _, d := range plan.Deals {
		var id string
		switch {
		case a.st.Refs["deal:"+d.Key] != "":
			id = a.st.Refs["deal:"+d.Key]
		case d.ExistingID != "":
			id = d.ExistingID
			a.ref(ctx, "deal:"+d.Key, "deal", id)
			a.props(ctx, core.EntityDeal, id, d.Props, true)
		default:
			in := crm.Deal{Name: d.Name, Stage: d.Stage, AmountCents: d.AmountCents, Notes: d.Notes}
			if cid := a.companyEntity(d.CompanyKey); cid != "" {
				in.CompanyID = &cid
			}
			if d.ContactKey != "" {
				ct := a.contactID[d.ContactKey]
				if ct == "" {
					ct = a.st.Refs["contact:"+d.ContactKey]
				}
				if ct != "" {
					in.ContactID = &ct
				}
			}
			if d.Owner != "" {
				o := d.Owner
				in.OwnerID = &o
			}
			made, err := a.crm.CreateDeal(ctx, a.org, a.actor, in)
			if err != nil {
				a.fail("deal %s: %v", d.Name, err)
				continue
			}
			id = made.ID
			if d.Created != nil {
				_, _ = a.db.Exec(ctx, `UPDATE deals SET created_at = $2 WHERE id = $1`, id, *d.Created)
			}
			a.props(ctx, core.EntityDeal, id, d.Props, false)
			a.ref(ctx, "deal:"+d.Key, "deal", id)
			a.logf("deal %s", d.Name)
		}
		a.dealID[d.Key] = id
	}
}

// links ties every task that named a company, contact or deal to it, so the
// record's page lists the task. The task stays the one task.
func (a *crmApply) links(ctx context.Context, plan *clickup.CRMPlan) {
	task := func(ext string) string { return a.st.TaskDocs[ext] }
	for _, c := range plan.Companies {
		cid := a.companyEntity(c.Key)
		if cid == "" {
			continue
		}
		for _, t := range c.Tasks {
			if d := task(t); d != "" {
				a.link(ctx, core.EntityDocument, d, core.EntityCompany, cid, "crm-source")
			}
		}
	}
	for _, c := range plan.Contacts {
		id := a.contactID[c.Key]
		if id == "" {
			id = a.st.Refs["contact:"+c.Key]
		}
		if id == "" {
			continue
		}
		for _, t := range c.Tasks {
			if d := task(t); d != "" {
				a.link(ctx, core.EntityDocument, d, core.EntityContact, id, "crm-source")
			}
		}
	}
	for _, dl := range plan.Deals {
		id := a.dealID[dl.Key]
		if id == "" {
			id = a.st.Refs["deal:"+dl.Key]
		}
		if id == "" {
			continue
		}
		for _, t := range dl.Tasks {
			if d := task(t); d != "" {
				a.link(ctx, core.EntityDocument, d, core.EntityDeal, id, "crm-source")
			}
		}
	}
}

// docsIn brings the docs ClickUp holds into Hearth's docs, in the space they
// lived in.
func (a *crmApply) docsIn(ctx context.Context, snap *clickup.CRMSnapshot, plan *clickup.CRMPlan) {
	members := map[string]bool{}
	for _, m := range snap.Members {
		members[m.Email] = true
	}
	kb := a.space(ctx, []string{"Knowledge base"})
	made := 0
	for _, d := range plan.Docs {
		if d.Done {
			continue
		}
		var space *string
		if len(d.Path) > 0 {
			if sp := a.space(ctx, d.Path); sp != "" {
				space = &sp
			}
		}
		if space == nil && kb != "" {
			space = &kb
		}
		p := docs.CreateParams{Kind: docs.KindWiki, Title: d.Title, Body: d.Body, BodyFormat: "markdown",
			SpaceID: space, CreatedAt: d.Created, UpdatedAt: d.Updated}
		if d.CreatorEmail != "" {
			if who := a.st.People[strings.ToLower(d.CreatorEmail)]; who != "" {
				p.CreatedBy = who
			}
		}
		doc, err := a.docs.Create(ctx, a.org, a.actor, p)
		if err != nil {
			a.fail("doc %s: %v", d.Title, err)
			continue
		}
		ref := doc.Ref()
		if err := a.docs.RecordExternalRef(ctx, a.org, ref, docs.ExternalRef{Source: clickup.CRMSource, ExternalID: "doc:" + d.ClickUpID}); err != nil {
			a.fail("record doc %s: %v", d.ClickUpID, err)
		}
		_ = a.docs.RecordExternalRef(ctx, a.org, ref, docs.ExternalRef{Source: clickup.Source, ExternalID: d.ClickUpID})
		if d.TaskID != "" {
			if t := a.st.TaskDocs[d.TaskID]; t != "" {
				a.link(ctx, core.EntityDocument, doc.ID, core.EntityDocument, t, "mention")
			}
		}
		if d.CompanyKey != "" {
			if cid := a.companyEntity(d.CompanyKey); cid != "" {
				a.link(ctx, core.EntityDocument, doc.ID, core.EntityCompany, cid, "crm-source")
			}
		}
		if p.CreatedBy != "" {
			a.ownDoc(ctx, doc.ID, p.CreatedBy)
		}
		made++
		if made%50 == 0 {
			a.logf("%d docs", made)
		}
	}
	a.logf("%d docs written", made)
}

// chat brings ClickUp's channels, direct messages and every message across. A
// channel keeps the members it had who have an account here, so a private one
// stays private. Messages go in as they were said, by who said them, at the
// time they were said, and raise no notification.
func (a *crmApply) chat(ctx context.Context, plan *clickup.CRMPlan) {
	made, msgs := 0, 0
	for _, cp := range plan.Chat {
		id := a.st.Refs["channel:"+cp.Key]
		if id == "" {
			vis := channels.Private
			if !cp.Private {
				vis = channels.Public
			}
			ch, err := a.chans.Create(ctx, a.org, cp.Creator, cp.Name, "Brought from ClickUp.", vis)
			if errors.Is(err, channels.ErrSlug) {
				ch, err = a.chans.Create(ctx, a.org, cp.Creator, cp.Name+" ("+cp.Key+")", "Brought from ClickUp.", vis)
			}
			if err != nil {
				a.fail("channel %s: %v", cp.Name, err)
				continue
			}
			id = ch.ID
			for _, m := range cp.Members {
				if _, err := a.db.Exec(ctx, `INSERT INTO channel_members (channel_id, principal_id, role, last_read_at)
					VALUES ($1,$2,'member',now()) ON CONFLICT DO NOTHING`, id, m); err != nil {
					a.fail("member of channel %s: %v", cp.Name, err)
				}
			}
			// The creator is only there to own it; a creator who was not in it stays out of a private one.
			inChannel := false
			for _, m := range cp.Members {
				inChannel = inChannel || m == cp.Creator
			}
			if cp.Private && !inChannel {
				_, _ = a.db.Exec(ctx, `DELETE FROM channel_members WHERE channel_id = $1 AND principal_id = $2`, id, cp.Creator)
			}
			if cp.CreatedAt != nil {
				_, _ = a.db.Exec(ctx, `UPDATE channels SET created_at = $2 WHERE id = $1`, id, *cp.CreatedAt)
			}
			// A chat brought from ClickUp lands archived: out of the channel list and the default views, kept whole, found by search.
			if _, err := a.db.Exec(ctx, `UPDATE channels SET source = 'clickup', archived_at = COALESCE(archived_at, now()) WHERE id = $1`, id); err != nil {
				a.fail("archive channel %s: %v", cp.Name, err)
			}
			a.ref(ctx, "channel:"+cp.Key, "channel", id)
			made++
		}
		parents := map[string]string{}
		for _, m := range cp.Messages {
			if m.Done {
				parents[m.Key] = a.st.Refs["msg:"+m.Key]
				continue
			}
			var parent *string
			if m.ParentID != "" {
				if p := parents[m.ParentID]; p != "" {
					parent = &p
				} else if p := a.st.Refs["msg:"+m.ParentID]; p != "" {
					parent = &p
				}
			}
			mid := uuid.NewString()
			at := time.Now()
			if m.At != nil {
				at = *m.At
			}
			if _, err := a.db.Exec(ctx, `INSERT INTO messages (id, org_id, channel_id, parent_id, author_id, body, created_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7)`, mid, a.org, id, parent, m.Author, m.Body, at); err != nil {
				a.fail("message %s: %v", m.Key, err)
				continue
			}
			parents[m.Key] = mid
			a.ref(ctx, "msg:"+m.Key, "message", mid)
			msgs++
		}
	}
	a.logf("%d channels and %d messages written", made, msgs)
}

// ownDoc makes a person the owner of a doc and gives them admin on it, the way a doc they made here would be.
func (a *crmApply) ownDoc(ctx context.Context, docID, principal string) {
	if err := setDocOwner(ctx, a.db, a.org, a.me, docID, principal); err != nil {
		a.fail("owner of doc %s: %v", docID, err)
	}
}

func setDocOwner(ctx context.Context, db *pgxpool.Pool, org, by, docID, principal string) error {
	if _, err := db.Exec(ctx, `UPDATE documents SET owner_id = $2 WHERE id = $1 AND org_id = $3`, docID, principal, org); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by)
		VALUES (gen_random_uuid(), $1, 'document', $2, $3, 'admin', $4) ON CONFLICT (entity_type, entity_id, subject_key) DO NOTHING`,
		org, docID, core.Subject{Kind: core.SubjectPrincipal, ID: principal}.Key(), by)
	return err
}

// docOwners gives every doc ClickUp holds the owner who made it there: the creator matched to a person here by email
// then name, else the fallback person. A doc is moved only while the import owner still holds it, so nobody's own work
// is taken back, and every change prints an UNDO line naming the old owner.
func docOwners(ctx context.Context, db *pgxpool.Pool, org, importOwner string, c *clickup.Client, fallbackEmail string, logf func(string, ...any)) error {
	fb, err := fallbackPrincipal(ctx, db, org, fallbackEmail)
	if err != nil {
		return err
	}
	st, err := loadCRMState(ctx, db, org)
	if err != nil {
		return err
	}
	team, err := c.TeamID(ctx)
	if err != nil {
		return err
	}
	members, err := c.Members(ctx)
	if err != nil {
		return err
	}
	byID := map[string]clickup.Person{}
	for _, m := range members {
		byID[m.ExternalID] = m
	}
	creators, err := c.DocCreators(ctx, team)
	if err != nil {
		return err
	}
	moved, kept, unknown := 0, 0, 0
	for id, creator := range creators {
		docID := st.Refs["doc:"+id]
		if docID == "" {
			docID = st.DocRefs[id]
		}
		if docID == "" {
			continue
		}
		who := ""
		if m, ok := byID[creator]; ok {
			who = st.People[strings.ToLower(m.Email)]
			if who == "" {
				who = st.People[strings.ToLower(m.DisplayName)]
			}
		}
		if who == "" {
			who = fb
			unknown++
		}
		var cur string
		if err := db.QueryRow(ctx, `SELECT owner_id::text FROM documents WHERE id = $1 AND org_id = $2`, docID, org).Scan(&cur); err != nil {
			return fmt.Errorf("read doc %s: %w", docID, err)
		}
		if cur != importOwner || cur == who {
			kept++
			continue
		}
		if err := setDocOwner(ctx, db, org, importOwner, docID, who); err != nil {
			return fmt.Errorf("owner of doc %s: %w", docID, err)
		}
		fmt.Printf("UNDO owner doc %s was %s now %s\n", docID, cur, who)
		moved++
	}
	logf("docs: %d owners set, %d left as they were, %d creators with no account here went to %s", moved, kept, unknown, fallbackEmail)
	return nil
}

// contactExtras carries the comments of a contact's ClickUp tasks onto the contact as notes, as they were said, by who said
// them and when, from the comments the gap snapshot already read. A comment is carried once: its id is recorded.
func (a *crmApply) contactExtras(ctx context.Context, c *clickup.ContactPlan, contactID string) {
	if a.gap == nil {
		return
	}
	for _, task := range c.Tasks {
		a.carried.attachments += len(a.gap.Attachments[task])
		for _, cm := range a.gap.Comments[task] {
			key := "comment:" + cm.ID
			if a.st.Refs[key] != "" {
				continue
			}
			who := cm.Author
			if who == "" {
				who = "someone"
			}
			at := time.Now()
			if cm.At != nil {
				at = *cm.At
			}
			act, err := a.crm.AddActivity(ctx, a.org, a.actor, crm.Activity{Kind: crm.ActNote, Title: "ClickUp comment",
				Body: "[" + who + " in ClickUp] " + cm.Body, OccurredAt: at, Targets: []core.Ref{{Type: core.EntityContact, ID: contactID}}})
			if err != nil {
				a.fail("comment %s: %v", cm.ID, err)
				continue
			}
			a.ref(ctx, key, "activity", act.ID)
			a.st.Refs[key] = act.ID
			a.carried.comments++
		}
	}
}
