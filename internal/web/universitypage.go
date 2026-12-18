package web

// EmberNet University: a person's training, and for the people who assign it, the assign form, everybody's progress and the list of
// who may assign. The courses themselves are taught on the learning platform; this page is Hearth's side of it.

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/university"
)

type uniCourse struct {
	ID, Title, Description string
	Lessons                int
}

type uniPerson struct{ ID, Name, Email string }

type uniRow struct {
	ID, Person, Course, CourseTitle, AssignedBy string
	Due, Status, StatusLabel, Certificate       string
	Error, TaskHref, CompletedOn                string
	// OpenHref opens the course on the platform through Vord, so a person with a Vord session lands in it with no sign-in page.
	OpenHref string
	Overdue  bool
}

// UniversityView is the data of the University page.
type UniversityView struct {
	// Available is false on a deployment with no learning platform connected.
	Available bool
	CanAssign bool
	// OpenURL is where the learning platform is, for the Open button on a course.
	OpenURL   string
	Courses   []uniCourse
	CourseErr string
	People    []uniPerson
	Assigners []uniPerson
	Mine      []uniRow
	All       []uniRow
	Notice    string
}

// uniEntry is the address that opens target on the platform through its Vord entry: signed in it goes straight there, and with a Vord session it
// signs in silently on the way, so the person never stops on a login page (apps ride the Vord session).
func uniEntry(base, target string) string {
	if base == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + "/api/method/emberops_vord.sso.start?redirect_to=" + url.QueryEscape(target)
}

func uniRowOf(a university.Assignment, now time.Time, base string) uniRow {
	r := uniRow{ID: a.ID, Person: a.Person, Course: a.Course, CourseTitle: a.CourseTitle, AssignedBy: a.AssignedByN, Status: a.Status,
		Certificate: a.Certificate, Error: a.EnrollError, Overdue: a.Overdue(now)}
	if a.DueAt != nil {
		r.Due = a.DueAt.Format("2006-01-02")
	}
	if a.CompletedAt != nil {
		r.CompletedOn = a.CompletedAt.Format("2006-01-02")
	}
	r.OpenHref = uniEntry(base, "/lms/courses/"+a.Course)
	if a.DocumentID != "" {
		r.TaskHref = "/documents/" + a.DocumentID
	}
	switch {
	case a.Status == university.StatusCompleted:
		r.StatusLabel = "Done"
	case r.Overdue:
		r.StatusLabel = "Overdue"
	case a.Status == university.StatusEnrolled:
		r.StatusLabel = "In progress"
	default:
		r.StatusLabel = "Starting"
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

func (s *Server) getUniversity(w http.ResponseWriter, r *http.Request) {
	if !s.universityOn(w, r) {
		return
	}
	id := auth.From(r.Context())
	v := &UniversityView{Available: s.uni.Available(), OpenURL: uniEntry(s.uniURL, "/lms")}
	now := time.Now()
	mine, err := s.uni.ForPerson(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "read training", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not load training")
		return
	}
	for _, a := range mine {
		v.Mine = append(v.Mine, uniRowOf(a, now, s.uniURL))
	}
	v.CanAssign, _ = s.uni.IsAssigner(r.Context(), id.OrgID, id.PrincipalID)
	if v.CanAssign {
		if all, err := s.uni.Everyone(r.Context(), id.OrgID); err == nil {
			for _, a := range all {
				v.All = append(v.All, uniRowOf(a, now, s.uniURL))
			}
		}
		if ppl, err := s.uni.People(r.Context(), id.OrgID); err == nil {
			for _, p := range ppl {
				v.People = append(v.People, uniPerson(p))
			}
		}
		if as, err := s.uni.Assigners(r.Context(), id.OrgID); err == nil {
			for _, p := range as {
				v.Assigners = append(v.Assigners, uniPerson(p))
			}
		}
		if v.Available {
			if cs, err := s.uni.Courses(r.Context()); err != nil {
				s.log.WarnContext(r.Context(), "list courses", "error", err)
				v.CourseErr = "The course list could not be read right now. Try again in a minute."
			} else {
				for _, c := range cs {
					v.Courses = append(v.Courses, uniCourse{ID: c.ID, Title: c.Title, Description: c.Description, Lessons: c.Lessons})
				}
			}
		}
	}
	v.Notice = r.URL.Query().Get("notice")
	s.render(w, r, "university", page{Title: "University", Uni: v})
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
	made, had, failed := 0, 0, 0
	for _, x := range res {
		switch {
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
		err = s.uni.AddAssigner(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("person"))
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
