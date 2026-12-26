// Package core is the shared domain vocabulary: entity kinds, access levels,
// and subject keys. It holds types and no logic, and it depends on nothing.
//
// It exists so that `tasks` and `docs` and `search` can talk about the same
// nouns without importing each other. It is emphatically NOT a place to put
// models or database structs. The predecessor had a shared data-access package
// that reached 24,769 lines precisely because it started as somewhere sensible
// to put one shared thing.
package core

import (
	"fmt"
	"strings"
)

// EntityType names a kind of thing that can be linked, granted, or given
// properties. Stored as text in the database rather than an enum, because a new
// entity type should be a code change and not a migration.
type EntityType string

const (
	EntityDocument EntityType = "document"
	EntityChannel  EntityType = "channel"
	EntitySpace    EntityType = "space"
	EntityContact  EntityType = "contact"
	EntityCompany  EntityType = "company"
	// EntityDeal is a sales opportunity (internal/crm).
	EntityDeal EntityType = "deal"
	EntityFile EntityType = "file"
	// EntityQuickNote is a person's own note (internal/quicknotes); a grant on it shares the note with somebody.
	EntityQuickNote EntityType = "quick_note"
	// EntitySite is a Sites intranet site (internal/sites); who reads or changes it is a grant on the site, or the department it belongs to.
	EntitySite EntityType = "site"
	// EntityMessage and EntityPrincipal exist because a mention is a link, and
	// a link needs both ends named. "This message mentions this person" and
	// "this message references this work order" are the same relation as every
	// other one in entity_links, which is why they go there rather than into a
	// mentions table that would need its own indexes and its own cleanup.
	EntityMessage   EntityType = "message"
	EntityPrincipal EntityType = "principal"
	// EntityTimeOff is a time-off request (internal/timeoff), so a
	// notification about one can link to it.
	EntityTimeOff EntityType = "time_off"
	// EntityDepartmentRequest is somebody asking which departments they belong
	// in (internal/deptreq), for the same reason.
	EntityDepartmentRequest EntityType = "department_request"
	// EntityTimeEntry is hours a manager sent back, so the person is told and the
	// notification opens the hours to fix. EntityTimeApproval is the same hours
	// corrected and waiting again, which opens the manager's Approvals page.
	EntityTimeEntry    EntityType = "time_entry"
	EntityTimeApproval EntityType = "time_approval"
	// EntityShift and EntityShiftRequest are a shift (internal/schedule) and a swap, drop or claim on one, so a
	// notification about them can link to the schedule.
	EntityShift        EntityType = "shift"
	EntityShiftRequest EntityType = "shift_request"
	// EntityCalendarEvent is an event somebody invited a person to, so the invitation can open the calendar on it.
	EntityCalendarEvent EntityType = "calendar_event"
	// EntityTraining is required training (EmberNet University): the Alert that names it opens the University page.
	EntityTraining EntityType = "training"
)

// Ref points at one specific thing.
type Ref struct {
	Type EntityType
	ID   string
}

func (r Ref) String() string { return string(r.Type) + ":" + r.ID }

// AccessLevel is ordered: view < comment < edit < admin. The ordering is the
// whole point, because effective access is the maximum over every applicable
// grant.
type AccessLevel string

const (
	AccessNone    AccessLevel = ""
	AccessView    AccessLevel = "view"
	AccessComment AccessLevel = "comment"
	AccessEdit    AccessLevel = "edit"
	AccessAdmin   AccessLevel = "admin"
)

// rank orders the levels. AccessNone is deliberately zero so that the zero value
// of AccessLevel denies, rather than granting view by accident.
func (a AccessLevel) rank() int {
	switch a {
	case AccessView:
		return 1
	case AccessComment:
		return 2
	case AccessEdit:
		return 3
	case AccessAdmin:
		return 4
	default:
		return 0
	}
}

// AtLeast reports whether a is sufficient for the required level.
func (a AccessLevel) AtLeast(required AccessLevel) bool {
	return a.rank() >= required.rank() && a.rank() > 0
}

// Max returns the higher of two levels.
func Max(a, b AccessLevel) AccessLevel {
	if a.rank() >= b.rank() {
		return a
	}
	return b
}

// Higher returns whichever of two levels grants more.
//
// Exists because a super admin's access is a FLOOR rather than a replacement:
// they get at least edit on everything, and keep admin on anything a grant
// already gave them. Taking one and discarding the other made being promoted
// remove somebody's ability to delete their own work.
func Higher(a, b AccessLevel) AccessLevel {
	if a.rank() >= b.rank() {
		return a
	}
	return b
}

// Valid reports whether a is a level the database will accept.
func (a AccessLevel) Valid() bool { return a.rank() > 0 }

// SubjectKind is the kind of thing a grant can be made to.
type SubjectKind string

const (
	SubjectPrincipal SubjectKind = "principal"
	SubjectChannel   SubjectKind = "channel"
	SubjectTeam      SubjectKind = "team"
	SubjectOrg       SubjectKind = "org"

	// SubjectSuper marks a caller who may reach everything.
	//
	// It is NOT a grant and is never written to grants.subject_key. ParseSubject
	// refuses it for exactly that reason: a row in the grants table claiming
	// this would be a permanent skeleton key that nothing revokes.
	//
	// It exists because "super admin" was a capability and document access is a
	// grant, so a super admin could see an entry in the approvals queue and get
	// a 404 opening the document behind it. The queue said yes and the document
	// said no, and both were working as written.
	//
	// Resolved once, in SubjectsFor, so the bypass costs one query per request
	// rather than one per permission check.
	SubjectSuper SubjectKind = "super"

	// SubjectService marks a caller that is not a person: an agent, a bot or a system account. It is not a grant either and is
	// never stored. It exists for one reason: the rule that a person who is not an admin sees only the tasks assigned to them
	// (TaskScoped) is about people, and an agent doing work on the company's behalf must keep seeing the tasks it is given.
	SubjectService SubjectKind = "service"

	// SubjectScope marks a caller who flipped the task toggle from Mine to a wider view, and says which: "all" (Everyone, for the
	// executive team) or "team" (My departments, or My department). It is not a grant and is never stored as one; SubjectsFor sets
	// it from the person's saved choice, only when they are still entitled to it, so an opened task, a search and a list all agree.
	SubjectScope SubjectKind = "scope"
)

// Subject is one entry in a caller's subject set: something they are, or
// something they belong to, that a grant might have been made to.
type Subject struct {
	Kind SubjectKind
	ID   string
}

// Key renders the subject in the form stored in grants.subject_key.
func (s Subject) Key() string { return string(s.Kind) + ":" + s.ID }

// ParseSubject reads a stored subject_key back into a Subject.
func ParseSubject(key string) (Subject, error) {
	kind, id, ok := strings.Cut(key, ":")
	if !ok || id == "" {
		return Subject{}, fmt.Errorf("core: malformed subject key %q", key)
	}
	switch SubjectKind(kind) {
	case SubjectPrincipal, SubjectChannel, SubjectTeam, SubjectOrg:
		return Subject{Kind: SubjectKind(kind), ID: id}, nil
	default:
		return Subject{}, fmt.Errorf("core: unknown subject kind %q", kind)
	}
}

// Subjects is everything a caller is, for permission purposes: themselves, every
// channel they are in, every team they belong to, and their org.
//
// It is computed once per request and bounded by the caller's own memberships,
// which is tens of entries. That bound is what lets every list query filter on
// it directly instead of maintaining a materialised access table.
type Subjects []Subject

// Keys renders the set for use as a SQL array parameter.
//
// SubjectSuper is left out. It is not a grant and nothing in grants.subject_key
// will ever match it, so including it would be a value shipped to the database
// on every query to be compared against nothing.
func (s Subjects) Keys() []string {
	keys := make([]string, 0, len(s))
	for _, sub := range s {
		if sub.Kind == SubjectSuper || sub.Kind == SubjectService || sub.Kind == SubjectScope {
			continue
		}
		keys = append(keys, sub.Key())
	}
	return keys
}

// SuperKey is not a subject anybody holds. GrantKeys appends it for a super admin, and a query that filters on grants
// lets it through with `$n::text[] @> ARRAY['*super']`, so one filter serves everybody and a super admin sees all.
const SuperKey = "*super"

// PrincipalKeyPrefix carries the caller's id beside SuperKey, so hearth_super_ok can keep a members_only space (Executive) closed to a
// super admin who is not filed under it.
const PrincipalKeyPrefix = "*p:"

// GrantKeys is Keys for a query that filters on grants by subject_key: the same keys, and for a super admin the one
// that sees everything, because a super admin holds no grant on work other people made.
func (s Subjects) GrantKeys() []string {
	keys := s.Keys()
	if s.Super() {
		keys = append(keys, SuperKey, PrincipalKeyPrefix+s.Principal())
	}
	return keys
}

// RestrictedOK is the filter that keeps a members_only space (Executive) closed to everybody who is not filed under it, for a
// row whose id is idExpr and whose caller is principalExpr (a placeholder or a quoted literal, as text).
//
// It reads the closed spaces once per statement (hearth_closed_spaces, a few rows) and lets a row through when its space is not
// among them. The check it replaces, hearth_restricted_ok, ran per row, and over the 7,700 documents a dashboard query looks at
// that was 2.7 seconds a query. For anything that is not a document or a space it is true.
func RestrictedOK(entityType EntityType, idExpr, principalExpr string) string {
	switch entityType {
	case EntitySpace:
		return "(" + idExpr + " NOT IN (SELECT c.id FROM hearth_closed_spaces(" + principalExpr + ") c))"
	case EntityDocument:
		return "NOT EXISTS (SELECT 1 FROM documents rd WHERE rd.id = " + idExpr +
			" AND rd.space_id IN (SELECT c.id FROM hearth_closed_spaces(" + principalExpr + ") c))"
	}
	return "TRUE"
}

// GrantsExists renders the permission filter every list query carries: an
// EXISTS against grants, or TRUE for a super admin.
//
// entityID is the column holding the row's id, and arg is whatever the caller
// uses to register a query parameter and get back its placeholder. Written here
// rather than inlined for a twenty-fifth time because the super-admin case has
// to be the same answer everywhere: a filter that lets somebody see a document
// on one page and not another is worse than either answer alone.
//
// For a super admin the keys are never referenced, so arg is not called and no
// parameter is registered. That matters: registering one and not referencing it
// leaves a bind with more parameters than the statement uses.
func (s Subjects) GrantsExists(entityType EntityType, entityID string, arg func(any) string) string {
	// A space held members_only (Executive) is closed to everybody who is not filed under it, a super admin included, so the filter
	// always asks hearth_restricted_ok too. It is true at once for anything that is not a document or a space, and for every row when
	// no space is members_only.
	only := ""
	if entityType == EntityDocument || entityType == EntitySpace {
		only = " AND " + RestrictedOK(entityType, entityID, arg(s.Principal()))
	}
	if s.TaskScoped() {
		only += " AND " + TaskScopeFor(s, entityID, arg(s.Principal()))
	}
	if s.Super() {
		return "(TRUE" + only + ")"
	}
	open := ""
	if entityType == EntityDocument && s.TaskScoped() && s.Scope() == ScopeTeam {
		open = " OR " + TeamTaskMatch(entityID, arg(s.Principal()))
	}
	return `((EXISTS (
	      SELECT 1 FROM grants g
	       WHERE g.entity_type = ` + arg(string(entityType)) + `
	         AND g.entity_id = ` + entityID + `
	         AND g.subject_key = ANY(` + arg(s.Keys()) + `)
	         AND (g.expires_at IS NULL OR g.expires_at > now()))` + open + `)` + only + `)`
}

// TaskScoped reports whether this caller sees only the tasks assigned to them: a person who is not an admin. Admins (super admin,
// which the owner holds too) and service accounts see tasks as before.
func (s Subjects) TaskScoped() bool {
	if len(s) == 0 {
		return false
	}
	for _, sub := range s {
		if sub.Kind == SubjectSuper || sub.Kind == SubjectService || (sub.Kind == SubjectScope && sub.ID == ScopeAll) {
			return false
		}
	}
	return true
}

// TeamLevel says how wide a view of the tasks somebody may switch the toggle to.
type TeamLevel string

const (
	// TeamNone: no toggle. Somebody in no department, who manages nobody.
	TeamNone TeamLevel = ""
	// TeamMember: Mine or My department (their peers, and what a manager opened to the department).
	TeamMember TeamLevel = "member"
	// TeamManager: Mine or My departments (the departments they manage and below, and the people who report to them).
	TeamManager TeamLevel = "manager"
	// TeamAll: Mine or Everyone. A super admin, and anybody filed directly under a members_only department (Executive).
	TeamAll TeamLevel = "all"
)

// TeamLevelSQL reads, for $1 the org and $2 the person, whether they are filed under a members_only department, manage a
// department or have people reporting to them, and belong to any department. TeamLevelOf turns the three into a level.
const TeamLevelSQL = `
	SELECT EXISTS (SELECT 1 FROM principal_departments pd JOIN spaces sp ON sp.id = pd.space_id
	                WHERE pd.principal_id = $2::text::uuid AND pd.org_id = $1 AND sp.members_only AND sp.deleted_at IS NULL),
	       EXISTS (SELECT 1 FROM space_managers m WHERE m.principal_id = $2::text::uuid AND m.org_id = $1)
	    OR EXISTS (SELECT 1 FROM principals r WHERE r.org_id = $1 AND r.approver_id = $2::text::uuid AND r.status = 'active'),
	       EXISTS (SELECT 1 FROM principal_departments pd JOIN spaces sp ON sp.id = pd.space_id
	                WHERE pd.principal_id = $2::text::uuid AND pd.org_id = $1 AND sp.deleted_at IS NULL)`

// TeamLevelOf is the one place the three answers of TeamLevelSQL become a level.
func TeamLevelOf(super, executive, manager, member bool) TeamLevel {
	switch {
	case super || executive:
		return TeamAll
	case manager:
		return TeamManager
	case member:
		return TeamMember
	}
	return TeamNone
}

// ScopeValidFor says whether a saved toggle choice is one this level may hold. "" (Mine) always is.
func ScopeValidFor(level TeamLevel, scope string) bool {
	switch scope {
	case "":
		return true
	case ScopeAll:
		return level == TeamAll
	case ScopeTeam:
		return level == TeamManager || level == TeamMember
	}
	return false
}

// The two wider views of the task toggle, besides Mine.
const (
	ScopeAll  = "all"
	ScopeTeam = "team"
)

// Scope is the wider task view this caller has switched on: ScopeAll, ScopeTeam, or "" for Mine.
func (s Subjects) Scope() string {
	for _, sub := range s {
		if sub.Kind == SubjectScope {
			return sub.ID
		}
	}
	return ""
}

// TaskScopeFor is the task filter for this caller: TaskScopeOK, and for somebody who switched the toggle to their team also the
// tasks TeamScopeOK lets them see. Everyone (ScopeAll) never reaches it, because TaskScoped is false then.
func TaskScopeFor(subjects Subjects, idExpr, principalExpr string) string {
	if subjects.Scope() == ScopeTeam {
		return "(" + TaskScopeOK(idExpr, principalExpr) + " OR " + TeamScopeOK(idExpr, principalExpr) + ")"
	}
	return TaskScopeOK(idExpr, principalExpr)
}

// TaskScopeOK is the filter that keeps a task to the people it concerns, for a row whose id is idExpr and whose caller is
// principalExpr (a placeholder or a quoted literal, as text). It is true for anything that is not a task.
//
// A task is the caller's when any of these holds, and for nobody else who is not an admin:
//   - they are an assignee (the primary or any extra one);
//   - they made it, and keep it after handing it to somebody else;
//   - they manage the department it is filed in, or one above it;
//   - it was shared with them by name (a grant made through a share, grants.shared);
//   - it is a subtask of a task that is assigned to them.
func TaskScopeOK(idExpr, principalExpr string) string {
	me := "NULLIF(" + principalExpr + "::text, '')::uuid"
	return "NOT EXISTS (SELECT 1 FROM documents tsd WHERE tsd.id = " + idExpr + " AND tsd.kind = 'task' AND NOT (" +
		// assigned
		"EXISTS (SELECT 1 FROM task_fields tsf WHERE tsf.document_id = tsd.id AND tsf.assignee_id = " + me + ")" +
		" OR EXISTS (SELECT 1 FROM document_assignees tsa WHERE tsa.document_id = tsd.id AND tsa.principal_id = " + me + ")" +
		// made by them
		" OR tsd.created_by = " + me +
		// a manager of its department or any above it
		" OR EXISTS (SELECT 1 FROM space_managers tsm WHERE tsm.principal_id = " + me + " AND tsm.space_id IN (" +
		"WITH RECURSIVE tsup AS (SELECT tsd.space_id AS id WHERE tsd.space_id IS NOT NULL" +
		" UNION ALL SELECT tss.parent_id FROM spaces tss JOIN tsup ON tss.id = tsup.id WHERE tss.parent_id IS NOT NULL)" +
		" SELECT id FROM tsup))" +
		// shared with them by name
		" OR EXISTS (SELECT 1 FROM grants tsg WHERE tsg.entity_type = 'document' AND tsg.entity_id = tsd.id AND tsg.shared" +
		" AND tsg.subject_key = 'principal:' || " + me + "::text AND (tsg.expires_at IS NULL OR tsg.expires_at > now()))" +
		// a subtask of a task assigned to them
		" OR EXISTS (SELECT 1 FROM task_fields tsp WHERE tsp.document_id = tsd.parent_id AND (tsp.assignee_id = " + me +
		" OR EXISTS (SELECT 1 FROM document_assignees tspa WHERE tspa.document_id = tsp.document_id AND tspa.principal_id = " + me + ")))" +
		"))"
}

// TeamScopeOK is the filter behind "My departments" and "My department", for a row whose id is idExpr and whose caller is
// principalExpr (a placeholder or a quoted literal, as text). It is true for anything that is not a task.
//
// A task is in somebody's team view when any of these holds, and for nobody else:
//   - it is filed in a department they manage, or in a department or folder under one;
//   - it is assigned (primary or extra) to somebody who reports to them (principals.approver_id);
//   - it is filed in a department they belong to, so a person sees their peers' tasks at their own level and not the tasks of the
//     departments beneath it;
//   - a manager turned its eyeball on (task_fields.team_visible) and it is filed in a department they belong to or above one.
//
// It is the query behind the toggle, and it only applies once somebody has flipped the toggle: nobody's Mine list is widened by it.
func TeamScopeOK(idExpr, principalExpr string) string {
	return "NOT EXISTS (SELECT 1 FROM documents tmd WHERE tmd.id = " + idExpr + " AND tmd.kind = 'task' AND NOT (" + teamCond(principalExpr) + "))"
}

// TeamTaskMatch is the positive form of TeamScopeOK: true only for a task that is in the caller's team view. A person who switched the
// toggle to their team is let in to such a task for viewing even though no grant names them, because department membership is
// never a grant row; the department's grants are copied onto its tasks, and a peer is not on them.
func TeamTaskMatch(idExpr, principalExpr string) string {
	return "EXISTS (SELECT 1 FROM documents tmd WHERE tmd.id = " + idExpr + " AND tmd.kind = 'task' AND (" + teamCond(principalExpr) + "))"
}

// teamCond is the team-view condition for the task row tmd, shared by TeamScopeOK and TeamTaskMatch.
func teamCond(principalExpr string) string {
	me := "NULLIF(" + principalExpr + "::text, '')::uuid"
	return "EXISTS (SELECT 1 FROM space_managers tmm WHERE tmm.principal_id = " + me + " AND tmm.space_id IN (" +
		"WITH RECURSIVE tmup AS (SELECT tmd.space_id AS id WHERE tmd.space_id IS NOT NULL" +
		" UNION ALL SELECT tms.parent_id FROM spaces tms JOIN tmup ON tms.id = tmup.id WHERE tms.parent_id IS NOT NULL)" +
		" SELECT id FROM tmup))" +
		" OR EXISTS (SELECT 1 FROM task_fields tmf JOIN principals tmp ON tmp.id = tmf.assignee_id" +
		" WHERE tmf.document_id = tmd.id AND tmp.approver_id = " + me + ")" +
		" OR EXISTS (SELECT 1 FROM document_assignees tmx JOIN principals tmq ON tmq.id = tmx.principal_id" +
		" WHERE tmx.document_id = tmd.id AND tmq.approver_id = " + me + ")" +
		" OR EXISTS (SELECT 1 FROM principal_departments tpd WHERE tpd.principal_id = " + me + " AND tpd.space_id = tmd.space_id)" +
		" OR (EXISTS (SELECT 1 FROM task_fields tmv WHERE tmv.document_id = tmd.id AND tmv.team_visible)" +
		" AND EXISTS (SELECT 1 FROM principal_departments tpe WHERE tpe.principal_id = " + me + " AND tpe.space_id IN (" +
		"WITH RECURSIVE tmdn AS (SELECT tmd.space_id AS id WHERE tmd.space_id IS NOT NULL" +
		" UNION ALL SELECT tmc.id FROM spaces tmc JOIN tmdn ON tmc.parent_id = tmdn.id)" +
		" SELECT id FROM tmdn)))"
}

// TeamOpen is the extra way in for a caller on the team toggle: a task in their team view, whatever grants it carries. Empty for
// anybody not on the team toggle, so Mine is never widened.
func TeamOpen(subjects Subjects, idExpr, principalExpr string) string {
	if subjects.Scope() != ScopeTeam {
		return ""
	}
	return TeamTaskMatch(idExpr, principalExpr)
}

// Super reports whether this caller may reach everything.
//
// Checked by the two places that decide access, LevelFor and VisibleFilter, so
// a super admin sees every document rather than only the ones somebody
// remembered to share with them.
func (s Subjects) Super() bool {
	for _, sub := range s {
		if sub.Kind == SubjectSuper {
			return true
		}
	}
	return false
}

// Principal returns the acting principal's id, or "" if the set has none.
func (s Subjects) Principal() string {
	for _, sub := range s {
		if sub.Kind == SubjectPrincipal {
			return sub.ID
		}
	}
	return ""
}

// MemberSpaces is a WITH RECURSIVE term named member_spaces: the spaces a
// principal reaches through department membership -- each department they are
// in and everything beneath it. principalParam is the placeholder holding the
// principal's id ("$4"); an empty id reaches nothing.
//
// Membership is never a grant row, and that is the point. Grants on a space
// are copied onto every document filed there, so a department grant shows
// every colleague's work. A member gets the department -- open it, file work
// into it -- and sees only the documents granted to them, their own. One
// definition, used by authz for a single space and by plant for the tree, so
// "what a member can see" cannot mean two things.
func MemberSpaces(principalParam string) string {
	return `member_spaces AS (
	    SELECT pd.space_id AS id, 0 AS depth
	      FROM principal_departments pd
	     WHERE pd.principal_id = NULLIF(` + principalParam + `::text, '')::uuid
	       AND NOT EXISTS (SELECT 1 FROM spaces x WHERE x.id = pd.space_id AND x.deleted_at IS NOT NULL)
	  UNION ALL
	    -- A space marked open_to_all is a department for everybody in its
	    -- organisation, with no row per person. This is how every account can
	    -- file a daily report from day one (migration 00044).
	    -- Not for a contractor account: it reaches what it was given and
	    -- nothing else, and this is everybody's.
	    SELECT s.id, 0 FROM spaces s
	     WHERE s.open_to_all AND s.deleted_at IS NULL
	       AND s.org_id = (SELECT p.org_id FROM principals p
	                        WHERE p.id = NULLIF(` + principalParam + `::text, '')::uuid
	                          AND NOT p.contractor)
	  UNION ALL
	    SELECT c.id, m.depth + 1 FROM spaces c
	      JOIN member_spaces m ON c.parent_id = m.id
	     WHERE m.depth < 10 AND c.deleted_at IS NULL
	)`
}

// ReachablePeople is a WITH RECURSIVE term pair, member_spaces and
// reachable_people: the people a contractor account may be shown. Themselves,
// and everybody who holds a live grant of their own on a space the account can
// open (a grant to it, or a department it is in, with what is beneath). It is
// what every list of colleagues (an assignee picker, a mention, a filter by
// person) is cut down to for a contractor account, so being given one folder
// does not hand over the names of everybody else.
//
// principalParam holds the account's id and keysParam its subject keys.
func ReachablePeople(principalParam, keysParam string) string {
	return MemberSpaces(principalParam) + `,
	reachable_people AS (
	    SELECT ` + principalParam + `::uuid AS id
	  UNION
	    SELECT substring(h.subject_key from 11)::uuid
	      FROM grants h
	     WHERE h.entity_type = 'space' AND h.subject_key LIKE 'principal:%'
	       AND (h.expires_at IS NULL OR h.expires_at > now())
	       AND h.entity_id IN (
	           SELECT g.entity_id FROM grants g
	            WHERE g.entity_type = 'space' AND g.subject_key = ANY(` + keysParam + `)
	              AND (g.expires_at IS NULL OR g.expires_at > now())
	           UNION
	           SELECT id FROM member_spaces)
	)`
}
