package web

// Daily report approvals: the list of reports waiting for the person who approves them (all of them for an admin), with an Approve
// button on each, and for an admin the departments whose reports are approved on filing. Who approves whom and who is auto-approved is
// set on the person's page (postPersonReportApproval).

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/reportappr"
)

// RAWaiting is one report waiting for approval.
type RAWaiting struct {
	DocID, Title, Author, Approver, Day, FiledAt string
}

// RAPage is the data of /reports/daily/approvals.
type RAPage struct {
	Waiting     []RAWaiting
	Admin       bool
	Departments []reportappr.Department
	Notice      string
}

func (s *Server) getReportApprovals(w http.ResponseWriter, r *http.Request) {
	if s.reportAppr == nil {
		s.fail(w, r, http.StatusNotFound, "no such page")
		return
	}
	id := auth.From(r.Context())
	list, admin, err := s.reportAppr.Pending(r.Context(), id.OrgID, id.PrincipalID)
	if err != nil {
		s.log.ErrorContext(r.Context(), "report approvals", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not load the reports")
		return
	}
	pg := RAPage{Admin: admin, Notice: r.URL.Query().Get("notice")}
	for _, x := range list {
		pg.Waiting = append(pg.Waiting, RAWaiting{DocID: x.DocID, Title: x.Title, Author: x.Author, Approver: x.Approver, Day: x.Day,
			FiledAt: x.FiledAt.Format("2006-01-02 15:04")})
	}
	if admin {
		pg.Departments, _ = s.reportAppr.Departments(r.Context(), id.OrgID)
	}
	s.render(w, r, "reportapprovals", page{Title: "Report approvals", RA: &pg})
}

func (s *Server) postReportApprove(w http.ResponseWriter, r *http.Request) {
	if s.reportAppr == nil {
		s.fail(w, r, http.StatusNotFound, "no such page")
		return
	}
	id := auth.From(r.Context())
	err := s.reportAppr.Approve(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("doc"))
	switch {
	case err == nil:
		http.Redirect(w, r, "/reports/daily/approvals?notice="+url.QueryEscape("Approved."), http.StatusSeeOther)
	case errors.Is(err, reportappr.ErrNotApprover):
		s.fail(w, r, http.StatusForbidden, err.Error())
	case errors.Is(err, reportappr.ErrNothingToApprove):
		http.Redirect(w, r, "/reports/daily/approvals?notice="+url.QueryEscape("That report is already approved."), http.StatusSeeOther)
	default:
		s.log.ErrorContext(r.Context(), "approve report", "error", err)
		s.fail(w, r, http.StatusInternalServerError, "could not approve that")
	}
}

// postReportApprovalDepartment: POST /reports/daily/approvals/department, one department's auto-approval. Admins only.
func (s *Server) postReportApprovalDepartment(w http.ResponseWriter, r *http.Request) {
	if s.reportAppr == nil {
		s.fail(w, r, http.StatusNotFound, "no such page")
		return
	}
	id := auth.From(r.Context())
	if err := s.reportAppr.SetDepartment(r.Context(), id.OrgID, id.PrincipalID, r.FormValue("space"), r.FormValue("auto") == "on"); err != nil {
		if errors.Is(err, auth.ErrNotOwner) {
			s.fail(w, r, http.StatusForbidden, "only the owner or a super admin can change that")
			return
		}
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	http.Redirect(w, r, "/reports/daily/approvals?notice="+url.QueryEscape("Saved."), http.StatusSeeOther)
}

// postPersonReportApproval: POST /people/{id}/report-approval, who approves a person's reports and whether they are auto-approved.
func (s *Server) postPersonReportApproval(w http.ResponseWriter, r *http.Request) {
	if s.reportAppr == nil {
		s.fail(w, r, http.StatusNotFound, "no such page")
		return
	}
	id := auth.From(r.Context())
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	err := s.reportAppr.SetPerson(r.Context(), id.OrgID, id.PrincipalID, r.PathValue("id"), r.FormValue("approver"), r.FormValue("auto") == "on")
	switch {
	case err == nil:
		http.Redirect(w, r, backTo(r, "/people/"+r.PathValue("id")), http.StatusSeeOther)
	case errors.Is(err, auth.ErrNotOwner):
		s.fail(w, r, http.StatusForbidden, "only the owner or a super admin can change that")
	default:
		s.fail(w, r, http.StatusBadRequest, err.Error())
	}
}
