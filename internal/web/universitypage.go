package web

// EmberNet University: a person's training, and for the people who assign it, the assign form, everybody's progress and the list of
// who may assign. The courses themselves are taught on the learning platform; this page is Hearth's side of it.

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/university"
	"github.com/Embernet-ai/hearth/internal/usearch"
)

type uniCourse struct {
	ID, Title, Description string
	Lessons                int
}

type uniPerson struct{ ID, Name, Email string }

type uniRow struct {
	ID, Person, PersonID, Course, CourseTitle, AssignedBy string
	Due, Status, StatusLabel, Certificate                 string
	Error, TaskHref, CompletedOn, AssignedOn              string
	// OpenHref opens the course on the platform through Vord, so a person with a Vord session lands in it with no sign-in page.
	OpenHref string
	// CertView and CertDownload open the person's certificate (a PDF from the platform) through the same entry. Empty until one is issued.
	CertView, CertDownload string
	// Progress is the percent of the course done, 0 to 100.
	Progress int
	Overdue  bool
}

// uniPersonRow is one person's training for a manager: the counts, and each course they hold.
type uniPersonRow struct {
	ID, Name, Email, AssignHref string
	Total, Done, Open, Overdue  int
	Rows                        []uniRow
}

// uniCourseRow is one course across the people a manager sees: how many hold it, how many finished, and who is behind.
type uniCourseRow struct {
	Course, Title              string
	Total, Done, Open, Overdue int
	Behind                     []string
}

// UniversityView is the data of the University page.
type UniversityView struct {
	// Available is false on a deployment with no learning platform connected.
	Available bool
	// Level is the screen the person gets: person, manager or executive.
	Level string
	// CanAssign is true when they may assign at all; CanName when they may also name who assigns (they reach everybody).
	CanAssign bool
	CanName   bool
	// OpenURL is where the learning platform is, for the Open button on a course.
	OpenURL   string
	Courses   []uniCourse
	CourseErr string
	// People are the people this person may assign (and see). Preselect is the one the Assign button of a row chose.
	People    []uniPerson
	Preselect string
	Assigners []uniPerson
	Mine      []uniRow
	// Team is every person they see besides themselves with what they hold, ByCourse is the same across courses, Behind is every overdue one.
	Team     []uniPersonRow
	ByCourse []uniCourseRow
	Behind   []uniRow
	// Totals of what is on the screen: MineOpen, MineDone, MineOverdue for the person; TeamOpen, TeamDone, TeamOverdue for the people.
	MineOpen, MineDone, MineOverdue int
	TeamOpen, TeamDone, TeamOverdue int
	Notice                          string
}

// uniEntry is the address that opens target on the platform through its Vord entry: signed in it goes straight there, and with a Vord session it
// signs in silently on the way, so the person never stops on a login page (apps ride the Vord session).
func uniEntry(base, target string) string {
	if base == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + "/api/method/emberops_vord.sso.start?redirect_to=" + url.QueryEscape(target)
}

// uniCertPath is the platform's address for a certificate as a PDF, in the print format the course set (the platform's default one).
func uniCertPath(name string) string {
	return "/api/method/frappe.utils.print_format.download_pdf?doctype=LMS+Certificate&name=" + url.QueryEscape(name) + "&no_letterhead=1"
}

func uniRowOf(a university.Assignment, now time.Time, base string) uniRow {
	r := uniRow{ID: a.ID, Person: a.Person, PersonID: a.PrincipalID, Course: a.Course, CourseTitle: a.CourseTitle, AssignedBy: a.AssignedByN, Status: a.Status,
		Certificate: a.Certificate, Error: a.EnrollError, Overdue: a.Overdue(now), AssignedOn: a.CreatedAt.In(docs.OfficeZone()).Format("2006-01-02")}
	if a.DueAt != nil {
		r.Due = a.DueAt.In(docs.OfficeZone()).Format("2006-01-02")
	}
	if a.CompletedAt != nil {
		r.CompletedOn = a.CompletedAt.Format("2006-01-02")
	}
	r.Progress = int(a.Progress + 0.5)
	r.Progress = min(max(r.Progress, 0), 100)
	if a.Status == university.StatusCompleted {
		r.Progress = 100
	}
	r.OpenHref = uniEntry(base, "/lms/courses/"+a.Course)
	if a.Certificate != "" {
		r.CertView = uniEntry(base, uniCertPath(a.Certificate))
		r.CertDownload = r.CertView
	}
	if a.DocumentID != "" {
		r.TaskHref = "/documents/" + a.DocumentID
	}
	switch {
	case a.Status == university.StatusCompleted:
		r.StatusLabel = "Done"
	case r.Overdue:
		r.StatusLabel = "Overdue"
	case a.Status == university.StatusAssigned:
		r.StatusLabel = "Starting"
	case r.Progress > 0:
		r.StatusLabel = "In progress"
	default:
		r.StatusLabel = "Not started"
	}
	return r
}

func (s *Server) universityOn(w http.ResponseWriter, r *http.Request) bool {
	if s.uni == nil {
		s.fail(w, r, http.StatusNotFound, "the University is not available on this deployment")
		return false
	}
	return true
}

// uniLoad reads everything the University screen shows for the signed-in person, as the screen's data. It is shared by the page and the phone.
func (s *Server) uniLoad(ctx context.Context, id *auth.Identity) (*UniversityView, university.Access, error) {
	v := &UniversityView{Available: s.uni.Available(), OpenURL: uniEntry(s.uniURL, "/lms")}
	now := time.Now()
	acc, err := s.uni.AccessOf(ctx, id.OrgID, id.PrincipalID)
	if err != nil {
		return nil, acc, err
	}
	v.Level, v.CanAssign, v.CanName = acc.Level(), acc.Assign, acc.Global && acc.Assign

	// The person's own progress is read from the platform as the page opens, so the bar is current; a slow platform keeps the last poll's.
	rctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	s.uni.RefreshPerson(rctx, id.OrgID, id.PrincipalID)
	cancel()
	mine, err := s.uni.ForPerson(ctx, id.OrgID, id.PrincipalID)
	if err != nil {
		return nil, acc, err
	}
	for _, a := range mine {
		r := uniRowOf(a, now, s.uniURL)
		v.Mine = append(v.Mine, r)
		switch {
		case r.Status == university.StatusCompleted:
			v.MineDone++
		case r.Overdue:
			v.MineOverdue++
			v.MineOpen++
		default:
			v.MineOpen++
		}
	}
	if !acc.SeesPeople() {
		return v, acc, nil
	}

	people, err := s.uni.PeopleFor(ctx, id.OrgID, id.PrincipalID, acc)
	if err != nil {
		return nil, acc, err
	}
	var ids []string
	byID := map[string]*uniPersonRow{}
	for _, p := range people {
		if v.CanAssign {
			v.People = append(v.People, uniPerson(p))
		}
		if p.ID == id.PrincipalID {
			continue
		}
		ids = append(ids, p.ID)
		v.Team = append(v.Team, uniPersonRow{ID: p.ID, Name: p.Name, Email: p.Email, AssignHref: "/university?assign=" + url.QueryEscape(p.ID) + "#assign"})
	}
	for i := range v.Team {
		byID[v.Team[i].ID] = &v.Team[i]
	}
	var theirs []university.Assignment
	if acc.Global {
		theirs, err = s.uni.Everyone(ctx, id.OrgID)
	} else {
		theirs, err = s.uni.ForPeople(ctx, id.OrgID, ids)
	}
	if err != nil {
		return nil, acc, err
	}
	courses := map[string]*uniCourseRow{}
	var order []string
	for _, a := range theirs {
		if a.PrincipalID == id.PrincipalID {
			continue
		}
		pr := byID[a.PrincipalID]
		if pr == nil {
			continue
		}
		r := uniRowOf(a, now, s.uniURL)
		pr.Rows = append(pr.Rows, r)
		pr.Total++
		c := courses[a.Course]
		if c == nil {
			c = &uniCourseRow{Course: a.Course, Title: a.CourseTitle}
			courses[a.Course] = c
			order = append(order, a.Course)
		}
		c.Total++
		switch {
		case r.Status == university.StatusCompleted:
			pr.Done++
			c.Done++
			v.TeamDone++
		case r.Overdue:
			pr.Overdue++
			pr.Open++
			c.Overdue++
			c.Open++
			c.Behind = append(c.Behind, r.Person)
			v.TeamOverdue++
			v.TeamOpen++
			v.Behind = append(v.Behind, r)
		default:
			pr.Open++
			c.Open++
			v.TeamOpen++
		}
	}
	for _, k := range order {
		v.ByCourse = append(v.ByCourse, *courses[k])
	}
	// The people furthest behind first, then the ones with the most open, then by name.
	sort.SliceStable(v.Team, func(i, j int) bool {
		a, b := v.Team[i], v.Team[j]
		if a.Overdue != b.Overdue {
			return a.Overdue > b.Overdue
		}
		if a.Open != b.Open {
			return a.Open > b.Open
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})

	if v.CanAssign && v.Available {
		if cs, err := s.uni.Courses(ctx); err != nil {
			s.log.WarnContext(ctx, "list courses", "error", err)
			v.CourseErr = "The course list could not be read right now. Try again in a minute."
		} else {
			for _, c := range cs {
				v.Courses = append(v.Courses, uniCourse{ID: c.ID, Title: c.Title, Description: c.Description, Lessons: c.Lessons})
			}
		}
	}
	if v.CanName {
		if as, err := s.uni.Assigners(ctx, id.OrgID); err == nil {
			for _, p := range as {
				v.Assigners = append(v.Assigners, uniPerson(p))
			}
		}
	}
	return v, acc, nil
}

func (s *Server) getUniversity(w http.ResponseWriter, r *http.Request) {
	if !s.universityOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	v, _, err := s.uniLoad(r.Context(), id)
	if err != nil {
		s.log.ErrorContext(r.Context(), "read training", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not load training")
		return
	}
	v.Preselect = r.URL.Query().Get("assign")
	v.Notice = r.URL.Query().Get("notice")
	s.render(w, r, "university", page{Title: "University", Uni: v, Wide: true})
}

// getAppUniversity is the phone's list: the signed-in person's own training, nothing of anybody else's.
func (s *Server) getAppUniversity(w http.ResponseWriter, r *http.Request) {
	if s.uni == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "the University is not available on this installation"})
		return
	}
	id := auth.From(r.Context())
	if id.Contractor || id.Guest {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "training is for staff"})
		return
	}
	rctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	s.uni.RefreshPerson(rctx, id.OrgID, id.PrincipalID)
	cancel()
	mine, err := s.uni.ForPerson(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "app training", "error", err)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not load training"})
		return
	}
	now := time.Now()
	out := make([]map[string]any, 0, len(mine))
	for _, a := range mine {
		x := uniRowOf(a, now, s.uniURL)
		out = append(out, map[string]any{"id": x.ID, "course": x.Course, "title": x.CourseTitle, "assigned_by": x.AssignedBy, "assigned_on": x.AssignedOn,
			"due": x.Due, "status": x.Status, "status_label": x.StatusLabel, "progress": x.Progress, "overdue": x.Overdue, "completed_on": x.CompletedOn,
			"open_url": x.OpenHref, "certificate_url": x.CertView, "task_id": a.DocumentID})
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"assignments": out})
}

// trainingFinder is unified search's training source: what the person holds, and for a manager what their people hold, by course or name.
type trainingFinder struct{ s *Server }

func (f trainingFinder) Training(ctx context.Context, orgID, principalID, q string, limit int) ([]usearch.EntryHit, error) {
	id := &auth.Identity{OrgID: orgID, PrincipalID: principalID}
	v, _, err := f.s.uniLoad(ctx, id)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(q))
	rows := append([]uniRow{}, v.Mine...)
	for _, p := range v.Team {
		rows = append(rows, p.Rows...)
	}
	var out []usearch.EntryHit
	for _, r := range rows {
		who := r.Person
		if r.PersonID == "" || r.PersonID == principalID || who == "" {
			who = "You"
		}
		if !strings.Contains(strings.ToLower(r.CourseTitle), needle) && !strings.Contains(strings.ToLower(who), needle) && !strings.Contains("training", needle) {
			continue
		}
		detail := who + ", " + strings.ToLower(r.StatusLabel)
		if r.Due != "" && r.Status != university.StatusCompleted {
			detail += ", due " + r.Due
		}
		out = append(out, usearch.EntryHit{ID: r.ID, Title: r.CourseTitle, Detail: detail, Href: "/university", Status: r.StatusLabel, Owner: who})
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// postUniversityAssign assigns a course to the people chosen, with an optional due date.
func (s *Server) postUniversityAssign(w http.ResponseWriter, r *http.Request) {
	if !s.universityOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	course := strings.TrimSpace(r.FormValue("course"))
	var due *time.Time
	if d := strings.TrimSpace(r.FormValue("due")); d != "" {
		// A due date is the end of that day in the office's time zone, so a person has the whole day.
		t, err := time.ParseInLocation("2006-01-02", d, docs.OfficeZone())
		if err != nil {
			s.fail(w, r, http.StatusBadRequest, "the due date is not a date")
			return
		}
		e := t.Add(24*time.Hour - time.Minute)
		due = &e
	}
	title := course
	if cs, err := s.uni.Courses(r.Context()); err == nil {
		for _, c := range cs {
			if c.ID == course {
				title = c.Title
			}
		}
	}
	res, err := s.uni.Assign(r.Context(), university.AssignInput{OrgID: id.OrgID, AssignerID: id.PrincipalID, People: r.Form["people"],
		Course: course, CourseTitle: title, DueAt: due},
		func(ctx context.Context, personID, ttl, body string, dueAt *time.Time) (string, error) {
			d, err := s.docs.Create(ctx, id.OrgID, id.Subjects, docs.CreateParams{Kind: docs.KindTask, Title: ttl, Body: body,
				BodyFormat: docs.FormatMarkdown, Task: &docs.TaskFields{Status: docs.StatusTodo, DueAt: dueAt}})
			if err != nil {
				return "", err
			}
			// Assigning on an update is what gives the person the task and rings their bell.
			if _, err := s.docs.Update(ctx, id.OrgID, id.Subjects, d.ID, docs.UpdateParams{ExpectedVersion: d.Version,
				Task: &docs.TaskPatch{AssigneeID: &personID}}); err != nil {
				return d.ID, err
			}
			return d.ID, nil
		})
	switch {
	case errors.Is(err, university.ErrNotAssigner):
		s.fail(w, r, http.StatusForbidden, err.Error())
		return
	case errors.Is(err, university.ErrInvalid):
		s.fail(w, r, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "university: invalid request: "))
		return
	case err != nil:
		s.log.ErrorContext(r.Context(), "assign training", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not assign the course")
		return
	}
	made, had, failed, outside := 0, 0, 0, 0
	for _, x := range res {
		switch {
		case errors.Is(x.Err, university.ErrOutOfScope):
			outside++
		case x.Err != nil:
			failed++
			s.log.ErrorContext(r.Context(), "assign training to one person", "person", x.PersonID, "error", x.Err)
		case x.Existing:
			had++
		default:
			made++
		}
	}
	msg := uniCount(made, "person was", "people were") + " assigned " + title + "."
	if had > 0 {
		msg += " " + uniCount(had, "person already has", "people already have") + " it."
	}
	if outside > 0 {
		msg += " " + uniCount(outside, "person is", "people are") + " outside the people you may assign."
	}
	if failed > 0 {
		msg += " " + uniCount(failed, "person", "people") + " could not be assigned; the log says why."
	}
	http.Redirect(w, r, "/university?notice="+url.QueryEscape(msg), http.StatusSeeOther)
}

func uniCount(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func (s *Server) postUniversityAssigner(w http.ResponseWriter, r *http.Request) {
	if !s.universityOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	var err error
	if r.PathValue("action") == "remove" {
		err = s.uni.RemoveAssigner(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("person"))
	} else {
		scope := r.FormValue("scope")
		if scope == "" {
			scope = university.ScopeDepartment
		}
		err = s.uni.AddAssignerScoped(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("person"), scope)
	}
	switch {
	case errors.Is(err, university.ErrNotAssigner):
		s.fail(w, r, http.StatusForbidden, err.Error())
	case errors.Is(err, university.ErrInvalid):
		s.fail(w, r, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "university: invalid request: "))
	case err != nil:
		s.log.ErrorContext(r.Context(), "change assigners", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not change who assigns training")
	default:
		http.Redirect(w, r, "/university", http.StatusSeeOther)
	}
}
