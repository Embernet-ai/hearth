package clickup

// Deciding what ClickUp's customer data becomes in Hearth's CRM.
//
// Nothing here writes. Plan takes a read of ClickUp and what Hearth already
// holds, and says, for every company, contact, deal, site and doc, whether it
// is already there (by the id an earlier run recorded, or by matching the
// record that exists) or is missing. Apply (crmapply.go) writes only the
// missing, and a second Plan after it reads zero missing.
//
// What counts as what, in the order the rules run:
//
//   - A folder under "White Team Service" is a customer company. A folder under
//     "White Team Projects" is a customer's project: the customer comes from the
//     job code on the folder (the same code the service lists carry), or from a
//     company already in Hearth whose name the folder names, and the project is
//     one of that company's sites.
//   - A task in the "Vendors" list is a vendor company when it is named like a
//     company, and a contact when it carries an email address.
//   - A task in "Prospecting", "Qualified Leads" or "Proposals & Quotes" is a
//     deal when it is named like an opportunity and not like a thing to do
//     ("Call", "Email", "Follow-up"). The company is the name before the dash.
//   - A task in "Partner Relationship Tracking" names a partner company.
//   - A task with a "Sales Stage", "Deal Value" or "Point of Contact" field set
//     is a company, a contact and a deal at once.
//   - An email address written in the body of a sales or partner task is a
//     contact at that task's company.
//   - Every task that names a company is linked to it, and the task stays the
//     one task: nothing here makes a second task.
//
// A company, contact or deal is matched to what Hearth has before one is made:
// companies by web domain, then by name, then by a name Hearth's begins with;
// contacts by email, then by name at the company.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// CRMSource is the external_refs source of everything this run records.
const CRMSource = "clickup-crm"

// HearthCompany is a company Hearth already has.
type HearthCompany struct {
	ID       string
	Name     string
	Domain   string
	Kind     string
	Contacts int
	Deals    int
	Sites    int
}

// HearthContact is a contact Hearth already has.
type HearthContact struct {
	ID        string
	Name      string
	Email     string
	CompanyID string
}

// CRMState is what Hearth holds, read in bulk.
type CRMState struct {
	Companies []HearthCompany
	Contacts  []HearthContact
	// DealsAt maps a company id to its deals, by squashed name, to the deal id.
	DealsAt map[string]map[string]string
	// SitesAt maps a company id to its sites' lower-cased names.
	SitesAt map[string][]string
	// Refs maps an external id recorded under CRMSource to the entity it made or matched.
	Refs map[string]string
	// TaskDocs maps a ClickUp task id to the Hearth document the first import made.
	TaskDocs map[string]string
	// DocRefs maps a ClickUp doc id to the Hearth document already holding it.
	DocRefs map[string]string
	// People maps a lower-cased email or name to a principal id.
	People map[string]string
	// Links holds "fromType:fromID>toType:toID>kind" for the entity_links this run makes.
	Links map[string]bool
	// SpaceByPath maps "a/b/c" (lower-cased names from the top) to a space id.
	SpaceByPath map[string]string
	// Properties maps "kind:key" to a defined CRM property.
	Properties map[string]bool

	emailIdx map[string]*HearthContact
	nameIdx  map[string]*HearthContact
}

// CompanyPlan is one company.
type CompanyPlan struct {
	Key     string
	Name    string
	Domain  string
	Kind    string
	Types   []string
	Notes   string
	Owner   string
	Match   *HearthCompany
	How     string
	Props   map[string]string
	Sites   []SitePlan
	Service [][]string
	Tasks   []string
	Done    bool
}

// SitePlan is one site of a company.
type SitePlan struct {
	Key       string
	Name      string
	Kind      string
	Location  string
	Equipment string
	Notes     string
	Done      bool
}

// ContactPlan is one contact.
type ContactPlan struct {
	Key        string
	Name       string
	Email      string
	Phone      string
	Title      string
	Notes      string
	CompanyKey string
	Owner      string
	Match      *HearthContact
	How        string
	Props      map[string]string
	Tasks      []string
	Done       bool
	// Imported marks a contact that came from ClickUp's Sales Imported Contacts list, one task per person.
	Imported bool
}

// DealPlan is one deal.
type DealPlan struct {
	Key         string
	Name        string
	Stage       string
	AmountCents int64
	Notes       string
	CompanyKey  string
	ContactKey  string
	Owner       string
	Props       map[string]string
	Tasks       []string
	Created     *time.Time
	ExistingID  string
	Done        bool
}

// DocPlan is one doc.
type DocPlan struct {
	ClickUpID    string
	Title        string
	Body         string
	Path         []string
	TaskID       string
	CreatorEmail string
	CompanyKey   string
	Created      *time.Time
	Updated      *time.Time
	ExistingID   string
	Done         bool
}

// CRMPlan is everything the read says Hearth should hold.
type CRMPlan struct {
	Companies []*CompanyPlan
	Contacts  []*ContactPlan
	Deals     []*DealPlan
	Docs      []*DocPlan
	Chat      []*ChatChannelPlan
	// Kinds says what each space path is in Hearth's tree, "folder" or "project", keyed by the lower-cased path
	// from the top, as the first import mirrored ClickUp: a folder is a folder, a list is a project.
	Kinds map[string]string
	// Skipped says why a task that looked like customer data was left a task.
	Skipped []string
}

// Counts is the plan's size by kind: how many, and how many are already in Hearth.
type Counts struct{ Total, Present int }

// Tally counts the plan by kind.
func (p *CRMPlan) Tally() map[string]Counts {
	out := map[string]Counts{}
	add := func(k string, done bool) {
		c := out[k]
		c.Total++
		if done {
			c.Present++
		}
		out[k] = c
	}
	for _, c := range p.Companies {
		add("companies", c.Done)
		for _, s := range c.Sites {
			add("sites", s.Done)
		}
	}
	for _, c := range p.Contacts {
		add("contacts", c.Done)
	}
	for _, d := range p.Deals {
		add("deals", d.Done)
	}
	for _, d := range p.Docs {
		add("docs", d.Done)
	}
	for _, c := range p.Chat {
		add("chat channels", c.Done)
		for _, m := range c.Messages {
			add("chat messages", m.Done)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Names
// ---------------------------------------------------------------------------

var (
	reNonAlnum   = regexp.MustCompile(`[^a-z0-9]+`)
	reParen      = regexp.MustCompile(`\([^)]*\)`)
	reEmail      = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	reJobCode    = regexp.MustCompile(`^([A-Z]{3,4})(\d{4})\b`)
	companyNoise = map[string]bool{"inc": true, "llc": true, "ltd": true, "limited": true, "corp": true,
		"corporation": true, "co": true, "company": true, "the": true, "gmbh": true, "sa": true, "cv": true,
		"lp": true, "llp": true, "plc": true}
)

// squash is a company name as it is compared: lower case, no punctuation, no
// legal suffix, no spaces.
func squash(name string) string { return Squash(name) }

// Squash is a company name as it is compared.
func Squash(name string) string {
	return squashWords(reParen.ReplaceAllString(name, " "))
}

// parenOf is what a name carries in brackets, "Zekelman Industries (Wheatland Tube)" being Wheatland Tube.
func parenOf(name string) string {
	var out []string
	for _, m := range reParen.FindAllString(name, -1) {
		out = append(out, strings.Trim(m, "() "))
	}
	return strings.Join(out, " ")
}

func squashWords(name string) string {
	name = strings.ToLower(strings.ReplaceAll(name, "&amp;", "and"))
	name = strings.ReplaceAll(name, "&", " and ")
	var keep []string
	for _, w := range strings.Fields(reNonAlnum.ReplaceAllString(name, " ")) {
		if !companyNoise[w] {
			keep = append(keep, w)
		}
	}
	return strings.Join(keep, "")
}

func domainOfEmail(e string) string {
	if i := strings.LastIndex(e, "@"); i >= 0 {
		return strings.ToLower(strings.TrimSpace(e[i+1:]))
	}
	return ""
}

func domainOfURL(u string) string {
	u = strings.ToLower(strings.TrimSpace(u))
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	u = strings.TrimPrefix(u, "www.")
	if i := strings.IndexAny(u, "/?#"); i >= 0 {
		u = u[:i]
	}
	return u
}

func rank(c HearthCompany) float64 {
	r := 1.0
	switch c.Kind {
	case "customer":
		r = 4
	case "prospect":
		r = 3
	case "vendor", "contractor", "manufacturer", "other":
		r = 2
	}
	if c.Domain != "" {
		r += 0.5
	}
	if c.Contacts > 0 {
		r += 0.2
	}
	if c.Deals > 0 {
		r += 0.2
	}
	return r
}

func better(a, b HearthCompany) bool {
	ra, rb := rank(a), rank(b)
	if ra != rb {
		return ra > rb
	}
	if len(a.Name) != len(b.Name) {
		return len(a.Name) < len(b.Name)
	}
	return a.ID < b.ID
}

// findCompany looks for the company Hearth already has: by domain, then by
// name, then by a name that begins with this one.
func (st *CRMState) findCompany(name, domain string) (*HearthCompany, string) {
	var best *HearthCompany
	pick := func(c *HearthCompany) {
		if best == nil || better(*c, *best) {
			best = c
		}
	}
	if d := strings.ToLower(strings.TrimSpace(domain)); d != "" {
		for i := range st.Companies {
			if strings.EqualFold(st.Companies[i].Domain, d) {
				pick(&st.Companies[i])
			}
		}
		if best != nil {
			return best, "domain"
		}
	}
	sq := squash(name)
	if sq == "" {
		return nil, ""
	}
	for i := range st.Companies {
		if squash(st.Companies[i].Name) == sq {
			pick(&st.Companies[i])
		}
	}
	if best != nil {
		return best, "name"
	}
	if len(sq) >= 5 {
		for i := range st.Companies {
			if p := parenOf(st.Companies[i].Name); p != "" && squashWords(p) == sq {
				pick(&st.Companies[i])
			}
		}
		if best != nil {
			return best, "name"
		}
	}
	if len(sq) >= 4 {
		for i := range st.Companies {
			c := &st.Companies[i]
			if cs := squash(c.Name); strings.HasPrefix(cs, sq) && (c.Kind == "customer" || c.Kind == "prospect" || c.Domain != "") {
				pick(c)
			}
		}
		if best != nil {
			return best, "prefix"
		}
	}
	return nil, ""
}

func (st *CRMState) findContact(email, name, companyID string) (*HearthContact, string) {
	if st.emailIdx == nil {
		st.emailIdx, st.nameIdx = make(map[string]*HearthContact, len(st.Contacts)), make(map[string]*HearthContact, len(st.Contacts))
		for i := range st.Contacts {
			c := &st.Contacts[i]
			if e := strings.ToLower(strings.TrimSpace(c.Email)); e != "" {
				if _, taken := st.emailIdx[e]; !taken {
					st.emailIdx[e] = c
				}
			}
			if c.CompanyID != "" {
				k := c.CompanyID + "|" + squash(c.Name)
				if _, taken := st.nameIdx[k]; !taken {
					st.nameIdx[k] = c
				}
			}
		}
	}
	if e := strings.ToLower(strings.TrimSpace(email)); e != "" {
		if c, ok := st.emailIdx[e]; ok {
			return c, "email"
		}
	}
	if companyID != "" && strings.TrimSpace(name) != "" {
		if c, ok := st.nameIdx[companyID+"|"+squash(name)]; ok {
			return c, "name"
		}
	}
	return nil, ""
}

// ---------------------------------------------------------------------------
// Reading a task's fields
// ---------------------------------------------------------------------------

// fieldText is a custom field's value as a person would write it. A dropdown
// holds the index of its option, so the option's name is what is read.
func fieldText(f FieldValue) string {
	switch v := f.Value.(type) {
	case string:
		return strings.TrimSpace(strings.TrimLeft(v, "'"))
	case float64:
		if f.Type == "select" {
			if i := int(v); i >= 0 && i < len(f.Options) {
				return f.Options[i]
			}
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		if v {
			return "yes"
		}
		return "no"
	case []any:
		var parts []string
		for _, x := range v {
			if s := strings.TrimSpace(fmt.Sprint(x)); s != "" && s != "<nil>" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		return ""
	case nil:
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(f.Value))
}

// skipField names the fields that ClickUp computes or that only drive its own
// screens. They are not data about a customer.
var skipField = map[string]bool{"progress auto": true, "progress": true, "ptogress": true, "completion": true,
	"💯 completion rate": true, "ratio of est. time used": true, "estimated time alert": true,
	"t-shirt sizing": true, "baseline_due_date": true, "baseline_duration": true, "baseline_start_date": true,
	"baseline_status": true, "pmo item type": true, "group": true, "project phase": true, "accounts": true}

func fieldsOf(t Task) map[string]string {
	out := map[string]string{}
	for _, f := range t.Fields {
		if skipField[strings.ToLower(strings.TrimSpace(f.Name))] {
			continue
		}
		if v := fieldText(f); v != "" {
			out[strings.TrimSpace(f.Name)] = v
		}
	}
	return out
}

func get(m map[string]string, names ...string) string {
	for _, n := range names {
		for k, v := range m {
			if strings.EqualFold(k, n) {
				return v
			}
		}
	}
	return ""
}

// propKey turns a field name into a CRM property key.
func PropKey(name string) string {
	k := strings.Trim(reNonAlnum.ReplaceAllString(strings.ToLower(name), "_"), "_")
	if k == "" {
		k = "field"
	}
	if k[0] >= '0' && k[0] <= '9' {
		k = "f_" + k
	}
	if len(k) > 40 {
		k = k[:40]
	}
	return k
}

var actionWords = []string{"call", "email", "e-mail", "talk", "ask", "send", "follow", "reach", "complete", "teams",
	"interview", "meeting", "meet", "set up", "setup", "research", "cold outreach", "tradeshow", "create", "review",
	"update", "schedule", "attend", "customer emails", "management", "week of", "automate", "final", "apply",
	"register", "own it", "sign", "starlink", "log", "draft", "prepare", "post", "follow-up", "followup", "check",
	"confirm", "book", "write", "join", "visit", "demo"}

var reActionAnywhere = regexp.MustCompile(`(?i)\b(schedule|follow[- ]?up|meeting|talk to|call|email|e-mail)\b`)

func looksLikeAction(title string) bool {
	t := strings.ToLower(strings.TrimSpace(title))
	if reActionAnywhere.MatchString(title) {
		return true
	}
	for _, w := range actionWords {
		if t == w || strings.HasPrefix(t, w+" ") || strings.HasPrefix(t, w+"-") || strings.HasPrefix(t, w+":") {
			return true
		}
	}
	return false
}

var reLead = regexp.MustCompile(`^(.+?)\s+(?:—|–|--|-|\(|:)\s*`)

// companyFromTitle reads the company a sales task is about: the words before
// the first dash, with a "Quote:" or "Proposal:" lead removed.
func companyFromTitle(title string) string {
	t := strings.TrimSpace(strings.ReplaceAll(title, "&amp;", "&"))
	for _, p := range []string{"Quote:", "Proposal:", "Quote -", "Re:"} {
		t = strings.TrimSpace(strings.TrimPrefix(t, p))
	}
	if m := reLead.FindStringSubmatch(t); m != nil {
		t = m[1]
	}
	if i := strings.Index(strings.ToLower(t), " at "); i > 0 {
		t = t[i+4:]
	}
	return strings.TrimSpace(strings.Trim(t, " .,;:"))
}

// atCompany reads "Call Eric Baker at Alanod Westlake Metal" as the company at the end.
var reAt = regexp.MustCompile(`(?i)\b(?:at|with)\s+([A-Z][\w&.\- ]{2,40}?)(?:\s+(?:—|–|-|re\b|regarding|to\b|about)|$)`)

func companyFromAction(title string) string {
	if m := reAt.FindStringSubmatch(strings.TrimSpace(title)); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// ---------------------------------------------------------------------------
// The plan
// ---------------------------------------------------------------------------

type planner struct {
	snap *CRMSnapshot
	st   *CRMState
	p    *CRMPlan
	// fallback is who owns a record whose ClickUp assignee has no account here.
	fallback string

	byKey   map[string]*CompanyPlan
	byMatch map[string]*CompanyPlan
	// recorded maps a company entity id to the key an earlier run recorded it under, so a company this run made
	// is found again under its own key and not as a fresh match.
	recorded map[string]string
	ckey     map[string]string // squash(name) -> company key, for companies this plan makes
	prefix   map[string]string // job code prefix -> company key
	contact  map[string]*ContactPlan
	dealKey  map[string]*DealPlan
}

// Plan decides what Hearth should hold. fallback is the principal id of the
// person who owns what has no owner of its own.
func Plan(snap *CRMSnapshot, st *CRMState, fallback string) *CRMPlan {
	rec := map[string]string{}
	for k, id := range st.Refs {
		if strings.HasPrefix(k, "company:") {
			rec[id] = strings.TrimPrefix(k, "company:")
		}
	}
	pl := &planner{snap: snap, st: st, recorded: rec, p: &CRMPlan{}, fallback: fallback,
		byKey: map[string]*CompanyPlan{}, byMatch: map[string]*CompanyPlan{}, ckey: map[string]string{}, prefix: map[string]string{},
		contact: map[string]*ContactPlan{}, dealKey: map[string]*DealPlan{}}
	pl.customers()
	pl.vendors()
	pl.fieldRecords()
	pl.importedContacts()
	pl.sales()
	pl.docs()
	pl.chat()
	pl.kinds()
	pl.finish()
	return pl.p
}

func (pl *planner) owner(t Task) (id, note string) {
	var unmatched []string
	for _, a := range t.Assignees {
		if id := pl.st.People[strings.ToLower(strings.TrimSpace(a))]; id != "" {
			return id, ""
		}
		unmatched = append(unmatched, a)
	}
	if len(unmatched) > 0 {
		return pl.fallback, "ClickUp assignee: " + strings.Join(unmatched, ", ")
	}
	return pl.fallback, ""
}

// company returns the plan for a company, making it when this is the first
// mention. key is stable across runs.
func (pl *planner) company(key, name, domain, kind string, types ...string) *CompanyPlan {
	if c := pl.byKey[key]; c != nil {
		return c
	}
	sq := squash(name)
	if k, ok := pl.ckey[sq]; ok && sq != "" {
		return pl.byKey[k]
	}
	c := &CompanyPlan{Key: key, Name: strings.TrimSpace(name), Domain: domain, Kind: kind, Types: types, Props: map[string]string{}}
	c.Match, c.How = pl.st.findCompany(c.Name, domain)
	if c.Match == nil && len(sq) >= 8 {
		// Two names for one new company: Dominion Liquid Tech and Dominion Liquid Technologies.
		for _, other := range pl.p.Companies {
			if other.Match != nil {
				continue
			}
			if os := squash(other.Name); len(os) >= 8 && (strings.HasPrefix(os, sq) || strings.HasPrefix(sq, os)) {
				if len(c.Name) > len(other.Name) {
					other.Name = c.Name
				}
				pl.byKey[key] = other
				pl.ckey[sq] = other.Key
				return other
			}
		}
	}
	if c.Match != nil {
		if k, ok := pl.recorded[c.Match.ID]; ok && k != key {
			if prior := pl.byKey[k]; prior != nil {
				pl.byKey[key] = prior
				pl.ckey[sq] = prior.Key
				return prior
			}
			c.Key = k
			pl.byKey[k] = c
		}
		if prior := pl.byMatch[c.Match.ID]; prior != nil {
			pl.byKey[key] = prior
			pl.ckey[sq] = prior.Key
			return prior
		}
		pl.byMatch[c.Match.ID] = c
	}
	pl.byKey[key] = c
	pl.ckey[sq] = key
	pl.p.Companies = append(pl.p.Companies, c)
	return c
}

func (pl *planner) linkTask(c *CompanyPlan, t Task) {
	for _, id := range c.Tasks {
		if id == t.ExternalID {
			return
		}
	}
	c.Tasks = append(c.Tasks, t.ExternalID)
}

// customers makes a company of every customer folder and a site of every
// customer project.
func (pl *planner) customers() {
	var serviceID, projectsID string
	for _, n := range pl.snap.Nodes {
		if n.Kind == NodeSpace {
			switch strings.ToLower(strings.TrimSpace(n.Name)) {
			case "white team service":
				serviceID = n.ID
			case "white team projects":
				projectsID = n.ID
			}
		}
	}
	skipFolder := map[string]bool{"on site customer requirements": true, "fireball internal work": true, "pre-clickup projects": true}
	// Service folders first: they name the customers and, through their list
	// names, the job code each customer's work carries.
	for _, f := range pl.snap.Nodes {
		if f.Kind != NodeFolder || f.ParentID != serviceID || serviceID == "" || skipFolder[strings.ToLower(strings.TrimSpace(f.Name))] {
			continue
		}
		name := strings.TrimSpace(strings.ReplaceAll(f.Name, "&amp;", "&"))
		c := pl.company("service:"+f.ID, name, "", "customer", "client")
		c.Service = append(c.Service, pl.snap.PathOf(f.ID))
		for _, l := range pl.snap.Nodes {
			if l.ParentID == f.ID && l.Kind == NodeList {
				if m := reJobCode.FindStringSubmatch(l.Name); m != nil {
					if _, taken := pl.prefix[m[1]]; !taken {
						pl.prefix[m[1]] = c.Key
					}
				}
			}
		}
	}
	// Project folders: a customer's project, a site of that customer.
	generic := regexp.MustCompile(`(?i)\b(program|support|services?|upgrade|protect|project|projects|update|consulting|phase|management)\b`)
	for _, f := range pl.snap.Nodes {
		if f.Kind != NodeFolder || f.ParentID != projectsID || projectsID == "" || skipFolder[strings.ToLower(strings.TrimSpace(f.Name))] {
			continue
		}
		title := strings.TrimSpace(strings.ReplaceAll(f.Name, "&amp;", "&"))
		var cp *CompanyPlan
		rest := title
		if m := reJobCode.FindStringSubmatch(title); m != nil {
			rest = strings.TrimSpace(title[len(m[0]):])
			if k, ok := pl.prefix[m[1]]; ok {
				cp = pl.byKey[k]
			}
		}
		if cp == nil {
			// A list inside the project that carries a service customer's name ("Shepherd Boy Follow Up").
			for _, l := range pl.snap.Nodes {
				if l.ParentID != f.ID || l.Kind != NodeList {
					continue
				}
				ls := squash(l.Name)
				for _, other := range pl.p.Companies {
					if os := squash(other.Name); len(os) >= 6 && strings.Contains(ls, os) && strings.HasPrefix(other.Key, "service:") {
						cp = other
					}
				}
			}
		}
		if cp == nil {
			// A company Hearth already has whose first word the title names.
			for _, w := range strings.Fields(rest) {
				if len(w) < 4 {
					continue
				}
				if h, how := pl.st.findCompany(w, ""); h != nil && how != "" && (h.Kind == "customer" || h.Kind == "prospect") {
					cp = pl.company("project-customer:"+squash(h.Name), h.Name, "", "customer", "client")
					break
				}
			}
		}
		if cp == nil && rest != "" && len(strings.Fields(rest)) <= 2 && !generic.MatchString(rest) {
			cp = pl.company("project-customer:"+squash(rest), rest, "", "customer", "client")
		}
		if cp == nil {
			pl.p.Skipped = append(pl.p.Skipped, "project folder "+title+": no customer named, left as work")
			continue
		}
		cp.Sites = append(cp.Sites, SitePlan{Key: "project:" + f.ID, Name: title, Kind: "project",
			Notes: "Project folder " + strings.Join(pl.snap.PathOf(f.ID), " / ") + " in ClickUp."})
		cp.Service = append(cp.Service, pl.snap.PathOf(f.ID))
		if m := reJobCode.FindStringSubmatch(title); m != nil {
			if _, taken := pl.prefix[m[1]]; !taken {
				pl.prefix[m[1]] = cp.Key
			}
		}
	}
}

// vendors reads the Vendors list.
func (pl *planner) vendors() {
	var tasks []CRMTask
	for _, t := range pl.snap.Tasks {
		if strings.EqualFold(t.ListName, "vendors") && strings.EqualFold(t.Space, "white team") {
			tasks = append(tasks, t)
		}
	}
	// A vendor company is a task named like a company, with no email of its own.
	var companies []*CompanyPlan
	var people []CRMTask
	for _, t := range tasks {
		f := fieldsOf(t.Task)
		title := strings.TrimSpace(strings.ReplaceAll(t.Title, "&amp;", "&"))
		switch {
		case get(f, "Email address") != "":
			people = append(people, t)
		case strings.Contains(title, " — ") || strings.Contains(title, " - ") || looksLikeAction(title) ||
			strings.HasPrefix(strings.ToLower(title), "sign "):
			// An action about a vendor: it stays work, linked to the vendor if one is named.
			if c := pl.vendorNamedIn(title, companies); c != nil {
				pl.linkTask(c, t.Task)
			}
		default:
			owner, note := pl.owner(t.Task)
			c := pl.company("vendor:"+t.ExternalID, title, "", "vendor", "vendor")
			if c.Owner == "" {
				c.Owner = owner
			}
			if body := strings.TrimSpace(t.Body); body != "" {
				c.Notes = body
			}
			if note != "" {
				c.Notes = strings.TrimSpace(c.Notes + "\n\n" + note)
			}
			c.Props["ClickUp status"] = t.Status
			pl.linkTask(c, t.Task)
			companies = append(companies, c)
		}
	}
	for _, t := range people {
		f := fieldsOf(t.Task)
		email := strings.ToLower(get(f, "Email address"))
		c := pl.companyForContact(email, companies)
		cp := pl.contactFrom(t.Task, t.Title, email, f, c, "vendor-contact:"+t.ExternalID)
		if addr := get(f, "Address"); addr != "" && c != nil {
			pl.addSite(c, "Main address", "office", addr)
		}
		_ = cp
	}
}

func (pl *planner) vendorNamedIn(title string, vendors []*CompanyPlan) *CompanyPlan {
	lt := strings.ToLower(title)
	for _, v := range vendors {
		if n := strings.ToLower(v.Name); n != "" && strings.HasPrefix(lt, n) {
			return v
		}
	}
	return nil
}

// companyForContact picks the vendor a contact belongs to: the one whose name
// the email domain spells (us-duct.com is USDUCT) or abbreviates (mt.com is
// Mettler Toledo).
func (pl *planner) companyForContact(email string, vendors []*CompanyPlan) *CompanyPlan {
	dom := domainOfEmail(email)
	label := strings.Split(dom, ".")[0]
	sq := reNonAlnum.ReplaceAllString(label, "")
	for _, v := range vendors {
		vs := squash(v.Name)
		initials := ""
		for _, w := range strings.Fields(reNonAlnum.ReplaceAllString(strings.ToLower(v.Name), " ")) {
			initials += w[:1]
		}
		if sq != "" && (vs == sq || (len(sq) >= 5 && subsequence(sq, vs)) || strings.HasPrefix(vs, sq) || strings.HasPrefix(sq, vs) || initials == sq ||
			strings.HasPrefix(sq, strings.ReplaceAll(strings.ToLower(strings.Fields(v.Name + " x")[0]), "-", ""))) {
			return v
		}
	}
	// No vendor task spells it: the company is the domain's own name.
	if label == "" {
		return nil
	}
	c := pl.company("domain:"+dom, strings.Title(strings.ReplaceAll(label, "-", " ")), dom, "vendor", "vendor") //nolint:staticcheck
	return c
}

// subsequence reports whether the letters of a appear in order within b, which
// is how rndequip.com reads as R & D Equipment.
func subsequence(a, b string) bool {
	i := 0
	for j := 0; j < len(b) && i < len(a); j++ {
		if a[i] == b[j] {
			i++
		}
	}
	return i == len(a)
}

// companyOfEmail is the company a body email belongs to: the one that holds its
// domain, else the task's company when the domain spells its name, else none.
func (pl *planner) companyOfEmail(email string, task *CompanyPlan) *CompanyPlan {
	dom := domainOfEmail(email)
	if h, _ := pl.st.findCompany("", dom); h != nil {
		return pl.company("match:"+h.ID, h.Name, "", h.Kind)
	}
	label := reNonAlnum.ReplaceAllString(strings.Split(dom, ".")[0], "")
	if task != nil && len(label) >= 3 {
		if ts := squash(task.Name); strings.HasPrefix(ts, label) || strings.HasPrefix(label, ts) || strings.Contains(ts, label) {
			return task
		}
		if task.Match != nil && strings.EqualFold(task.Match.Domain, dom) {
			return task
		}
	}
	return nil
}

func (pl *planner) addSite(c *CompanyPlan, name, kind, location string) {
	for _, s := range c.Sites {
		if strings.EqualFold(s.Name, name) || strings.EqualFold(s.Location, location) {
			return
		}
	}
	c.Sites = append(c.Sites, SitePlan{Key: "address:" + squash(location), Name: name, Kind: kind, Location: location})
}

func (pl *planner) contactFrom(t Task, name, email string, f map[string]string, c *CompanyPlan, key string) *ContactPlan {
	email = strings.ToLower(strings.TrimSpace(email))
	if email != "" {
		key = "email:" + email
	}
	if strings.EqualFold(strings.TrimSpace(name), email) || strings.TrimSpace(name) == "" {
		name = nameFromEmail(email)
	}
	if cp := pl.contact[key]; cp != nil {
		if len(t.ExternalID) > 0 {
			cp.Tasks = append(cp.Tasks, t.ExternalID)
		}
		return cp
	}
	owner, note := pl.owner(t)
	cp := &ContactPlan{Key: key, Name: strings.TrimSpace(name), Email: email, Owner: owner, Props: map[string]string{}}
	cp.Phone = get(f, "Work Phone", "Mobile Phone")
	cp.Title = get(f, "Job Title")
	var notes []string
	if all := get(f, "All Phone #s"); all != "" {
		notes = append(notes, "Phone numbers: "+all)
	}
	if addr := get(f, "Address"); addr != "" {
		notes = append(notes, "Address: "+addr)
	}
	if note != "" {
		notes = append(notes, note)
	}
	cp.Notes = strings.Join(notes, "\n")
	if c != nil {
		cp.CompanyKey = c.Key
	}
	for k, v := range f {
		cp.Props[k] = v
	}
	var companyID string
	if c != nil && c.Match != nil {
		companyID = c.Match.ID
	}
	cp.Match, cp.How = pl.st.findContact(email, cp.Name, companyID)
	if t.ExternalID != "" {
		cp.Tasks = append(cp.Tasks, t.ExternalID)
	}
	pl.contact[key] = cp
	pl.p.Contacts = append(pl.p.Contacts, cp)
	return cp
}

// fieldRecords reads tasks that carry a company, a contact and a deal in their
// custom fields (Company, Point of Contact, Sales Stage, Deal Value).
func (pl *planner) fieldRecords() {
	for _, t := range pl.snap.Tasks {
		f := fieldsOf(t.Task)
		stage, value, poc, comp := get(f, "Sales Stage"), get(f, "Deal Value"), get(f, "Point of Contact"), get(f, "Company", "Company Name")
		if stage == "" && value == "" && poc == "" {
			continue
		}
		name := comp
		if name == "" {
			name = strings.TrimSpace(t.Title)
		}
		owner, note := pl.owner(t.Task)
		c := pl.company("field:"+t.ExternalID, name, domainOfURL(get(f, "Website")), "customer", "client")
		if c.Owner == "" {
			c.Owner = owner
		}
		if addr := get(f, "Address"); addr != "" {
			pl.addSite(c, "Main address", "office", addr)
		}
		for _, k := range []string{"Company", "Company Name", "Website", "Region", "Source of Lead", "Location"} {
			if v := get(f, k); v != "" {
				c.Props[k] = v
			}
		}
		if c.Domain == "" {
			c.Domain = domainOfURL(get(f, "Website"))
		}
		pl.linkTask(c, t.Task)
		var contact *ContactPlan
		if email := get(f, "Email address"); email != "" || poc != "" {
			nm := poc
			if nm == "" {
				nm = email
			}
			contact = pl.contactFrom(t.Task, nm, email, f, c, "field-contact:"+t.ExternalID)
		}
		if stage != "" || value != "" {
			d := &DealPlan{Key: "deal:" + t.ExternalID, Name: strings.TrimSpace(t.Title), Stage: stageFor(stage), CompanyKey: c.Key,
				Owner: owner, Props: map[string]string{}, Tasks: []string{t.ExternalID}, Created: t.CreatedAt}
			if cents, ok := dollars(value); ok {
				d.AmountCents = cents
			}
			var notes []string
			if body := strings.TrimSpace(t.Body); body != "" {
				notes = append(notes, body)
			}
			if p := get(f, "Probability %"); p != "" {
				notes = append(notes, "Probability: "+p+"%")
			}
			if stage != "" {
				notes = append(notes, "ClickUp sales stage: "+stage)
			}
			if note != "" {
				notes = append(notes, note)
			}
			d.Notes = strings.Join(notes, "\n\n")
			for k, v := range f {
				d.Props[k] = v
			}
			if contact != nil {
				d.ContactKey = contact.Key
			}
			pl.addDeal(d, c)
		}
	}
}

// importedContacts reads Sales / CRM / Imported Contacts: one task per person, the rest of a contact book. Each is a Hearth
// contact and never a task. A contact is matched to the one Hearth has by email, then by name at the company the task names,
// and a person on several tasks is one contact. Every field value is carried: the first email is the address, the first phone
// of Primary or Work is the phone, and every field is also kept on the record's custom fields.
func (pl *planner) importedContacts() {
	for _, t := range pl.snap.Tasks {
		if !strings.EqualFold(t.Space, "sales") || !strings.EqualFold(strings.TrimSpace(t.ListName), "imported contacts") {
			continue
		}
		f := map[string]string{}
		for _, fv := range t.Fields {
			if v := fieldText(fv); v != "" {
				f[strings.TrimSpace(fv.Name)] = v
			}
		}
		name := strings.TrimSpace(strings.ReplaceAll(t.Title, "&amp;", "&"))
		email := ""
		if raw := get(f, "Email address"); raw != "" {
			for _, e := range reEmail.FindAllString(raw, -1) {
				email = strings.ToLower(e)
				break
			}
		}
		if name == "" && email == "" {
			continue
		}
		var c *CompanyPlan
		if co := get(f, "Company", "Company Name"); co != "" {
			c = pl.company("contact-company:"+squash(co), co, domainOfURL(get(f, "Website")), "prospect", "prospect")
			pl.linkTask(c, t.Task)
		}
		ff := map[string]string{}
		for k, v := range f {
			if !strings.EqualFold(k, "Email address") {
				ff[k] = v
			}
		}
		if ph := get(f, "Primary Phone"); ph != "" && get(f, "Work Phone") == "" {
			ff["Work Phone"] = ph
		}
		cp := pl.contactFrom(t.Task, name, email, ff, c, "imported:"+t.ExternalID)
		cp.Imported = true
	}
}

func stageFor(s string) string {
	l := strings.ToLower(s)
	switch {
	case strings.Contains(l, "won") || strings.Contains(l, "closed won"):
		return "won"
	case strings.Contains(l, "lost"):
		return "lost"
	case strings.Contains(l, "contract") || strings.Contains(l, "proposal") || strings.Contains(l, "quote"):
		return "proposal"
	case strings.Contains(l, "meeting") || strings.Contains(l, "demo"):
		return "meeting"
	case strings.Contains(l, "qualif") || strings.Contains(l, "screen"):
		return "screening"
	}
	return "new"
}

func dollars(s string) (int64, bool) {
	s = strings.NewReplacer("$", "", ",", "", " ", "").Replace(s)
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return int64(v*100 + 0.5), true
}

func (pl *planner) addDeal(d *DealPlan, c *CompanyPlan) {
	if pl.dealKey[d.Key] != nil {
		return
	}
	pl.dealKey[d.Key] = d
	pl.p.Deals = append(pl.p.Deals, d)
	_ = c
}

var reWordOK = regexp.MustCompile(`^(?:[A-Z0-9][\p{L}0-9'.&\-]*|[/&+()]|of|and|de|del|la|the|for|von|van)$`)

// nameFit says a run of words reads as a company name: every word capitalized
// or a connector, at most six, not an outline heading like "A. Dosing control".
func nameFit(name string) bool {
	ws := strings.Fields(name)
	if len(ws) == 0 || len(ws) > 6 {
		return false
	}
	if regexp.MustCompile(`^[A-Z]\.$`).MatchString(ws[0]) {
		return false
	}
	for _, w := range ws {
		if !reWordOK.MatchString(w) {
			return false
		}
	}
	return true
}

var companyWords = map[string]bool{"inc": true, "llc": true, "ltd": true, "corp": true, "corporation": true, "company": true,
	"technologies": true, "technology": true, "robotics": true, "systems": true, "automation": true, "industries": true,
	"group": true, "tube": true, "labs": true, "solutions": true, "controls": true, "engineering": true, "manufacturing": true,
	"products": true, "partners": true, "associates": true, "contractors": true, "electric": true, "energy": true}

// companyish says a name reads as a company and not as a person: one word, or
// a word a company name carries.
func companyish(name string) bool {
	ws := strings.Fields(name)
	if len(ws) == 1 {
		return true
	}
	for _, w := range ws {
		if companyWords[strings.ToLower(strings.Trim(w, ".,"))] {
			return true
		}
	}
	return false
}

// resolve finds the company a title is about. A company Hearth has, or one
// already in the plan, is found from the longest run of leading words that
// names one. A new company is made only when create is set and the words
// before the first dash read as a company name.
func (pl *planner) resolve(title string, create bool, key string, kind string, types ...string) *CompanyPlan {
	t := strings.TrimSpace(strings.ReplaceAll(title, "&amp;", "&"))
	for _, p := range []string{"Quote:", "Proposal:", "Re:"} {
		t = strings.TrimSpace(strings.TrimPrefix(t, p))
	}
	lead := companyFromTitle(t)
	cands := []string{lead}
	ws := strings.Fields(t)
	for n := min(len(ws), 5); n >= 1; n-- {
		cands = append(cands, strings.Trim(strings.Join(ws[:n], " "), " .,;:—–-"))
	}
	for _, cand := range cands {
		if len(squash(cand)) < 3 {
			continue
		}
		if k, ok := pl.ckey[squash(cand)]; ok {
			return pl.byKey[k]
		}
		if h, how := pl.st.findCompany(cand, ""); h != nil && how != "" {
			return pl.company("match:"+h.ID, h.Name, "", h.Kind)
		}
	}
	if create && nameFit(lead) && companyish(lead) {
		return pl.company(key+squash(lead), lead, "", kind, types...)
	}
	return nil
}

// sales reads the pipeline, quote and partner lists, and the emails written in
// their bodies.
func (pl *planner) sales() {
	stageByList := map[string]string{"prospecting": "screening", "qualified leads": "meeting", "proposals & quotes": "proposal"}
	for _, t := range pl.snap.Tasks {
		if !strings.EqualFold(t.Space, "sales") {
			continue
		}
		ln := strings.ToLower(t.ListName)
		stage, isPipe := stageByList[ln]
		isPartner := ln == "partner relationship tracking"
		if !isPipe && !isPartner {
			continue
		}
		title := strings.TrimSpace(strings.ReplaceAll(t.Title, "&amp;", "&"))
		action := looksLikeAction(title)
		var c *CompanyPlan
		owner, note := pl.owner(t.Task)
		switch {
		case action:
			// Work about a company that exists: linked, never made a company of.
			if name := companyFromAction(title); name != "" {
				c = pl.resolve(name, false, "", "")
			}
			if c == nil {
				c = pl.resolve(title, false, "", "")
			}
		case isPartner:
			c = pl.resolve(title, true, "partner:", "other", "partner")
			if c == nil {
				pl.p.Skipped = append(pl.p.Skipped, "partner task "+title+": no company named")
				continue
			}
		default:
			c = pl.resolve(title, true, "prospect:", "prospect", "prospect")
			if c == nil {
				pl.p.Skipped = append(pl.p.Skipped, "sales task "+title+": no company named")
				continue
			}
		}
		if c == nil {
			continue
		}
		if c.Owner == "" {
			c.Owner = owner
		}
		pl.linkTask(c, t.Task)
		var contact *ContactPlan
		for _, em := range uniq(reEmail.FindAllString(t.Body+" "+title, -1)) {
			if strings.HasSuffix(strings.ToLower(em), "@fireballz.ai") || strings.HasSuffix(strings.ToLower(em), "@embernet.ai") || isRoleMailbox(em) {
				continue
			}
			name := nameBefore(t.Body, em)
			if name == "" {
				name = em
			}
			cp := pl.contactFrom(t.Task, name, em, map[string]string{}, pl.companyOfEmail(em, c), "body-contact:"+em)
			if contact == nil {
				contact = cp
			}
		}
		if !action && !isPartner {
			d := &DealPlan{Key: "deal:" + t.ExternalID, Name: title, Stage: stage, CompanyKey: c.Key, Owner: owner,
				Props: map[string]string{}, Tasks: []string{t.ExternalID}, Created: t.CreatedAt}
			notes := strings.TrimSpace(t.Body)
			if note != "" {
				notes = strings.TrimSpace(notes + "\n\n" + note)
			}
			d.Notes = notes
			d.Props["ClickUp status"] = t.Status
			if contact != nil {
				d.ContactKey = contact.Key
			}
			for k, v := range fieldsOf(t.Task) {
				d.Props[k] = v
			}
			pl.addDeal(d, c)
		}
	}
}

var reNameBefore = regexp.MustCompile(`([A-Z][\p{L}'.\-]+(?:\s+[A-Z][\p{L}'.\-]+){0,3})\s*(?:[,\-—–:(]\s*[^@\n]{0,40}?)?\s*[—–\-:(,]*\s*$`)

// nameBefore reads the name written just ahead of an email address.
func nameBefore(body, email string) string {
	i := strings.Index(body, email)
	if i <= 0 {
		return ""
	}
	lead := body[:i]
	if j := strings.LastIndexAny(lead, "\n·;"); j >= 0 {
		lead = lead[j+1:]
	}
	lead = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(lead), "—–-:(,<[ "))
	if k := strings.LastIndex(lead, "Contact:"); k >= 0 {
		lead = lead[k+8:]
	}
	if k := strings.LastIndex(lead, "Contacts:"); k >= 0 {
		lead = lead[k+9:]
	}
	if m := reNameBefore.FindStringSubmatch(strings.TrimSpace(lead)); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// roleMailboxes are addresses of a desk and not a person.
var roleMailboxes = map[string]bool{"info": true, "service": true, "sales": true, "support": true, "contact": true,
	"admin": true, "office": true, "hello": true, "noreply": true, "no-reply": true, "orders": true, "quotes": true}

func isRoleMailbox(email string) bool {
	local := strings.ToLower(email)
	if i := strings.Index(local, "@"); i >= 0 {
		local = local[:i]
	}
	if i := strings.Index(local, "."); i >= 0 {
		local = local[:i]
	}
	return roleMailboxes[local]
}

// nameFromEmail reads a person's name off the front of their address: jane.doe@x.com is Jane Doe.
func nameFromEmail(email string) string {
	local := email
	if i := strings.Index(local, "@"); i >= 0 {
		local = local[:i]
	}
	var parts []string
	for _, w := range strings.FieldsFunc(local, func(r rune) bool { return r == '.' || r == '_' || r == '-' }) {
		if w != "" {
			parts = append(parts, strings.ToUpper(w[:1])+w[1:])
		}
	}
	if len(parts) == 0 {
		return email
	}
	return strings.Join(parts, " ")
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		l := strings.ToLower(s)
		if !seen[l] {
			seen[l] = true
			out = append(out, s)
		}
	}
	return out
}

// docs plans every doc ClickUp holds that Hearth does not.
func (pl *planner) docs() {
	// Which companies own a folder, so a doc filed under it links to them.
	byPath := map[string]string{}
	for _, c := range pl.p.Companies {
		for _, p := range c.Service {
			byPath[strings.ToLower(strings.Join(p, "/"))] = c.Key
		}
	}
	for _, d := range pl.snap.Docs {
		dp := &DocPlan{ClickUpID: d.ID, Title: strings.TrimSpace(d.Name), Body: d.Content, CreatorEmail: d.CreatorEmail,
			Created: d.CreatedAt, Updated: d.UpdatedAt}
		if dp.Title == "" {
			dp.Title = "Untitled ClickUp doc"
		}
		switch d.ParentType {
		case 4, 5, 6:
			dp.Path = pl.snap.PathOf(d.ParentID)
			if len(dp.Path) >= 3 {
				// A doc on a list sits with its folder's work.
			}
		case 1:
			dp.TaskID = d.ParentID
			for _, t := range pl.snap.Tasks {
				if t.ExternalID == d.ParentID {
					dp.Path = pl.snap.PathOf(t.ListID)
					break
				}
			}
		}
		if len(dp.Path) > 0 {
			for n := len(dp.Path); n >= 2; n-- {
				if k, ok := byPath[strings.ToLower(strings.Join(dp.Path[:n], "/"))]; ok {
					dp.CompanyKey = k
					break
				}
			}
		}
		if id := pl.st.DocRefs[d.ID]; id != "" {
			dp.ExistingID, dp.Done = id, true
		} else if id := pl.st.Refs["doc:"+d.ID]; id != "" {
			dp.ExistingID, dp.Done = id, true
		}
		pl.p.Docs = append(pl.p.Docs, dp)
	}
}

// kinds records what every space path the plan files things under is.
func (pl *planner) kinds() {
	pl.p.Kinds = map[string]string{}
	byName := map[string]Node{}
	for _, n := range pl.snap.Nodes {
		byName[n.ID] = n
	}
	mark := func(id string) {
		for seen := 0; id != "" && seen < 6; seen++ {
			n, ok := byName[id]
			if !ok {
				return
			}
			path := pl.snap.PathOf(id)
			switch n.Kind {
			case NodeFolder:
				pl.p.Kinds[strings.ToLower(strings.Join(path, "/"))] = "folder"
			case NodeList:
				pl.p.Kinds[strings.ToLower(strings.Join(path, "/"))] = "project"
			}
			id = n.ParentID
		}
	}
	for _, n := range pl.snap.Nodes {
		if n.Kind != NodeSpace {
			mark(n.ID)
		}
	}
}

// finish settles what is already in Hearth: a company, contact, deal or site
// whose id an earlier run recorded is done; a deal with the same name at the
// company is that deal.
// folderOwners gives each customer the person ClickUp had working its folders
// most, so the account is owned by who did the work.
func (pl *planner) folderOwners() {
	folderOf := map[string]*CompanyPlan{}
	for _, c := range pl.p.Companies {
		for _, path := range c.Service {
			folderOf[strings.ToLower(strings.Join(path, "/"))] = c
		}
	}
	tally := map[*CompanyPlan]map[string]int{}
	for _, t := range pl.snap.Tasks {
		if t.FolderID == "" {
			continue
		}
		path := pl.snap.PathOf(t.FolderID)
		c := folderOf[strings.ToLower(strings.Join(path, "/"))]
		if c == nil {
			continue
		}
		for _, a := range t.Assignees {
			if id := pl.st.People[strings.ToLower(strings.TrimSpace(a))]; id != "" {
				if tally[c] == nil {
					tally[c] = map[string]int{}
				}
				tally[c][id]++
			}
		}
	}
	for _, c := range pl.p.Companies {
		if c.Owner != "" {
			continue
		}
		best, n := "", 0
		for id, k := range tally[c] {
			if k > n || (k == n && id < best) {
				best, n = id, k
			}
		}
		if best == "" {
			best = pl.fallback
		}
		c.Owner = best
	}
}

func (pl *planner) finish() {
	pl.folderOwners()
	for _, c := range pl.p.Companies {
		if id := pl.st.Refs["company:"+c.Key]; id != "" {
			c.Done = true
		}
		for i := range c.Sites {
			if pl.st.Refs["site:"+c.Key+":"+c.Sites[i].Key] != "" {
				c.Sites[i].Done = true
			}
		}
	}
	for _, c := range pl.p.Contacts {
		if pl.st.Refs["contact:"+c.Key] != "" {
			c.Done = true
		}
	}
	for _, d := range pl.p.Deals {
		if id := pl.st.Refs["deal:"+d.Key]; id != "" {
			d.Done, d.ExistingID = true, id
			continue
		}
		c := pl.byKey[d.CompanyKey]
		if c != nil && c.Match != nil {
			if id := pl.st.DealsAt[c.Match.ID][squash(d.Name)]; id != "" {
				d.ExistingID, d.Done = id, true
			}
		}
	}
	sort.SliceStable(pl.p.Companies, func(i, j int) bool { return pl.p.Companies[i].Name < pl.p.Companies[j].Name })
}

// LinkTally counts the entity_links the plan wants (a task to the company,
// contact or deal it named, and a company to its service folders) and how many
// are already in Hearth.
func (p *CRMPlan) LinkTally(st *CRMState) Counts {
	var out Counts
	add := func(key string) {
		out.Total++
		if st.Links[key] {
			out.Present++
		}
	}
	cid := map[string]string{}
	for _, c := range p.Companies {
		id := st.Refs["company:"+c.Key]
		if id == "" && c.Match != nil {
			id = c.Match.ID
		}
		cid[c.Key] = id
		for _, t := range c.Tasks {
			if d := st.TaskDocs[t]; d != "" {
				add("document:" + d + ">company:" + id + ">crm-source")
			}
		}
		for _, path := range c.Service {
			if sp := st.SpaceByPath[strings.ToLower(strings.Join(path, "/"))]; sp != "" {
				add("company:" + id + ">space:" + sp + ">service")
			} else {
				out.Total++
			}
		}
	}
	for _, c := range p.Contacts {
		id := st.Refs["contact:"+c.Key]
		for _, t := range c.Tasks {
			if d := st.TaskDocs[t]; d != "" {
				add("document:" + d + ">contact:" + id + ">crm-source")
			}
		}
	}
	for _, dl := range p.Deals {
		id := st.Refs["deal:"+dl.Key]
		if id == "" {
			id = dl.ExistingID
		}
		for _, t := range dl.Tasks {
			if d := st.TaskDocs[t]; d != "" {
				add("document:" + d + ">deal:" + id + ">crm-source")
			}
		}
	}
	return out
}
