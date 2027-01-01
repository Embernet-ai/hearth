package web

// The Marketing, Forms and Social areas, and the Tools launcher.
//
// Hearth is the interface and each area calls the API of the app the installation runs for it. Everything is read and
// write: list, create, edit, publish or schedule, delete, and the results. An area whose app is not set up still opens, and
// says what to set, so the rail is the same everywhere and nothing is hidden behind a switch.

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"github.com/Embernet-ai/hearth/internal/auth"
	"github.com/Embernet-ai/hearth/internal/remotearchive"
	"github.com/Embernet-ai/hearth/internal/userzone"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/forms"
	"github.com/Embernet-ai/hearth/internal/mautic"
	"github.com/Embernet-ai/hearth/internal/social"
	"github.com/Embernet-ai/hearth/internal/tools"
)

const areaTimeout = 45 * time.Second

func (s *Server) areaCtx(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), areaTimeout)
}

// back redirects to an area with a note.
func areaBack(w http.ResponseWriter, r *http.Request, path string, q url.Values, msg string, err error) {
	if q == nil {
		q = url.Values{}
	}
	if err != nil {
		q.Set("notice", areaErr(err))
	} else if msg != "" {
		q.Set("notice", msg)
	}
	to := path
	if len(q) > 0 {
		to += "?" + q.Encode()
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func areaErr(err error) string {
	switch {
	case errors.Is(err, social.ErrRateLimited):
		return err.Error()
	case errors.Is(err, social.ErrNotOffered):
		return "The publishing app on this installation does not offer that."
	case errors.Is(err, forms.ErrNotFound):
		return "That form is not there any more."
	}
	var api *mautic.APIError
	if errors.As(err, &api) && api.Status == http.StatusNotFound {
		return "That is not there any more."
	}
	return strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(err.Error(), "mautic: "), "forms: "), "social: ")
}

func intOf(s string) int64 { n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64); return n }

func idsOf(vals []string) []int64 {
	var out []int64
	for _, v := range vals {
		if n := intOf(v); n > 0 {
			out = append(out, n)
		}
	}
	return out
}

// ---- Tools ----------------------------------------------------------------------------------------------------------

// ToolsView is the Tools page.
type ToolsView struct {
	Tools []tools.Tool
}

func (s *Server) getTools(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "tools", page{Title: "Tools", ToolsList: &ToolsView{Tools: s.tools}})
}

// ---- Marketing ------------------------------------------------------------------------------------------------------

// MarketingView is the Marketing page: emails, campaigns and segments, one tab at a time.
type MarketingView struct {
	Configured bool
	Tab        string
	Notice     string
	Search     string
	Emails     []mautic.Email
	Campaigns  []mautic.Campaign
	Segments   []mautic.Segment
	// Edit is the email or campaign being changed, and EditSegment the segment; New opens the form for a new one.
	Email    *mautic.Email
	Campaign *mautic.Campaign
	Segment  *mautic.Segment
	New      bool
	Total    int
	// Contacts is the people tab: the list, or the one being changed with the segments it can join.
	Contacts []mautic.Contact
	Contact  *mautic.Contact
}

func (s *Server) getMarketing(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v := &MarketingView{Configured: s.marketing != nil, Tab: q.Get("tab"), Notice: q.Get("notice"), Search: q.Get("q"), New: q.Get("new") != ""}
	if v.Tab != "campaigns" && v.Tab != "segments" && v.Tab != "contacts" {
		v.Tab = "emails"
	}
	if s.marketing != nil {
		ctx, cancel := s.areaCtx(r)
		defer cancel()
		id := intOf(q.Get("edit"))
		var err error
		// Segments are needed on every tab: an email and a campaign both choose them.
		if v.Segments, err = s.marketing.SegmentList(ctx); err != nil {
			v.Notice = areaErr(err)
		}
		hid := s.remote.Hidden(ctx, auth.From(r.Context()).OrgID, remotearchive.KindSegment)
		kept := v.Segments[:0]
		for _, sg := range v.Segments {
			if !hid[strconv.FormatInt(sg.ID, 10)] {
				kept = append(kept, sg)
			}
		}
		v.Segments = kept
		switch v.Tab {
		case "emails":
			if id > 0 {
				v.Email, err = s.marketing.GetEmail(ctx, id)
			} else if !v.New {
				v.Emails, v.Total, err = s.marketing.Emails(ctx, v.Search, 50, 0)
				v.Emails = withoutArchived(v.Emails, s.remote.Hidden(ctx, auth.From(r.Context()).OrgID, remotearchive.KindEmail), func(e mautic.Email) int64 { return e.ID })
			}
		case "campaigns":
			if id > 0 {
				var all []mautic.Campaign
				all, _, err = s.marketing.Campaigns(ctx, "", 200, 0)
				for i := range all {
					if all[i].ID == id {
						all[i].Contacts, _ = s.marketing.CampaignContacts(ctx, id)
						v.Campaign = &all[i]
					}
				}
			} else if !v.New {
				v.Campaigns, v.Total, err = s.marketing.Campaigns(ctx, v.Search, 50, 0)
				v.Campaigns = withoutArchived(v.Campaigns, s.remote.Hidden(ctx, auth.From(r.Context()).OrgID, remotearchive.KindCampaign), func(c mautic.Campaign) int64 { return c.ID })
				for i := range v.Campaigns {
					v.Campaigns[i].Contacts, _ = s.marketing.CampaignContacts(ctx, v.Campaigns[i].ID)
				}
			}
			if v.Emails == nil {
				v.Emails, _, _ = s.marketing.Emails(ctx, "", 100, 0)
			}
		case "contacts":
			if id > 0 {
				v.Contact, err = s.marketing.GetContact(ctx, id)
			} else if !v.New {
				v.Contacts, v.Total, err = s.marketing.Contacts(ctx, v.Search, 50, 0)
				v.Contacts = withoutArchived(v.Contacts, s.remote.Hidden(ctx, auth.From(r.Context()).OrgID, remotearchive.KindContact), func(c mautic.Contact) int64 { return c.ID })
			}
			if v.Emails == nil {
				v.Emails, _, _ = s.marketing.Emails(ctx, "", 100, 0)
			}
		case "segments":
			if id > 0 {
				for i := range v.Segments {
					if v.Segments[i].ID == id {
						v.Segment = &v.Segments[i]
					}
				}
			}
		}
		if err != nil {
			v.Notice = areaErr(err)
		}
	}
	s.render(w, r, "marketing", page{Title: "Marketing", Marketing: v})
}

func (s *Server) marketingAct(w http.ResponseWriter, r *http.Request, tab, done string, act func(ctx context.Context) error) {
	if s.marketing == nil {
		s.fail(w, r, http.StatusNotFound, "Marketing is not set up on this installation")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	ctx, cancel := s.areaCtx(r)
	defer cancel()
	areaBack(w, r, "/marketing", url.Values{"tab": {tab}}, done, act(ctx))
}

// publishUp reads a schedule from the form: a date and time in the person's own terms, kept as the app wants them.
func publishUp(r *http.Request, field string) string {
	v := strings.TrimSpace(r.FormValue(field))
	if v == "" {
		return ""
	}
	// The person types their own clock, so it is read in their zone, and kept as the instant it is.
	t, err := time.ParseInLocation("2006-01-02T15:04", v, userzone.From(r.Context()))
	if err != nil {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05+00:00")
}

func (s *Server) postMarketingEmail(w http.ResponseWriter, r *http.Request) {
	s.marketingAct(w, r, "emails", "Saved.", func(ctx context.Context) error {
		in := mautic.EmailInput{Name: strings.TrimSpace(r.FormValue("name")), Subject: strings.TrimSpace(r.FormValue("subject")),
			Type: r.FormValue("type"), HTML: r.FormValue("html"), Published: r.FormValue("published") == "on",
			PublishUp: publishUp(r, "publish_up"), Segments: idsOf(r.Form["segment"]),
			FromName: strings.TrimSpace(r.FormValue("from_name")), FromAddress: strings.TrimSpace(r.FormValue("from_address"))}
		if in.Name == "" || in.Subject == "" {
			return errors.New("an email needs a name and a subject")
		}
		_, err := s.marketing.SaveEmail(ctx, intOf(r.FormValue("id")), in)
		return err
	})
}

func (s *Server) postMarketingEmailPublish(w http.ResponseWriter, r *http.Request) {
	s.marketingAct(w, r, "emails", "Done.", func(ctx context.Context) error {
		return s.marketing.SetEmailPublished(ctx, intOf(r.PathValue("id")), r.FormValue("on") == "on")
	})
}

func (s *Server) postMarketingEmailSend(w http.ResponseWriter, r *http.Request) {
	s.marketingAct(w, r, "emails", "Sent to its segments.", func(ctx context.Context) error {
		return s.marketing.SendEmail(ctx, intOf(r.PathValue("id")))
	})
}

func (s *Server) postMarketingEmailDelete(w http.ResponseWriter, r *http.Request) {
	s.marketingAct(w, r, "emails", "Archived.", func(ctx context.Context) error {
		return s.archiveRemote(ctx, r, remotearchive.KindEmail)
	})
}

func (s *Server) postMarketingCampaign(w http.ResponseWriter, r *http.Request) {
	s.marketingAct(w, r, "campaigns", "Saved.", func(ctx context.Context) error {
		in := mautic.CampaignInput{Name: strings.TrimSpace(r.FormValue("name")), Description: strings.TrimSpace(r.FormValue("description")),
			Published: r.FormValue("published") == "on", PublishUp: publishUp(r, "publish_up"), PublishDown: publishUp(r, "publish_down"),
			Segments: idsOf(r.Form["segment"]), EmailID: intOf(r.FormValue("email")), DelayDays: int(intOf(r.FormValue("delay_days")))}
		if in.Name == "" {
			return errors.New("a campaign needs a name")
		}
		if intOf(r.FormValue("id")) == 0 && (in.EmailID == 0 || len(in.Segments) == 0) {
			return errors.New("a new campaign needs the email it sends and the segments it sends to")
		}
		_, err := s.marketing.SaveCampaign(ctx, intOf(r.FormValue("id")), in)
		return err
	})
}

func (s *Server) postMarketingCampaignPublish(w http.ResponseWriter, r *http.Request) {
	s.marketingAct(w, r, "campaigns", "Done.", func(ctx context.Context) error {
		return s.marketing.SetCampaignPublished(ctx, intOf(r.PathValue("id")), r.FormValue("on") == "on")
	})
}

func (s *Server) postMarketingCampaignDelete(w http.ResponseWriter, r *http.Request) {
	s.marketingAct(w, r, "campaigns", "Archived.", func(ctx context.Context) error {
		return s.archiveRemote(ctx, r, remotearchive.KindCampaign)
	})
}

func (s *Server) postMarketingSegment(w http.ResponseWriter, r *http.Request) {
	s.marketingAct(w, r, "segments", "Saved.", func(ctx context.Context) error {
		name := strings.TrimSpace(r.FormValue("name"))
		if name == "" {
			return errors.New("a segment needs a name")
		}
		alias := strings.Trim(strings.Map(func(c rune) rune {
			switch {
			case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
				return c
			case c >= 'A' && c <= 'Z':
				return c + 32
			}
			return '-'
		}, name), "-")
		_, err := s.marketing.SaveSegment(ctx, intOf(r.FormValue("id")), name, alias, strings.TrimSpace(r.FormValue("description")), r.FormValue("published") == "on")
		return err
	})
}

func (s *Server) postMarketingSegmentDelete(w http.ResponseWriter, r *http.Request) {
	s.marketingAct(w, r, "segments", "Archived.", func(ctx context.Context) error {
		return s.archiveRemote(ctx, r, remotearchive.KindSegment)
	})
}

// ---- Forms ----------------------------------------------------------------------------------------------------------

// FormsView is the Forms page.
type FormsView struct {
	Configured bool
	Notice     string
	Forms      []FormRow
	Form       *FormRow
	Questions  string // the editor's text for Form
	New        bool
	Results    *forms.Results
	// Quiz is how many questions carry an answer key, 0 for a form that is not a quiz.
	Quiz int
	// Headings maps a question id to what it asks, so a result column reads as the question.
	Headings map[string]string
	Order    []string
}

// FormRow is a form with how to show its state.
type FormRow struct {
	forms.Form
	Label       string
	PublishDate string
	CloseDate   string
}

func rowOf(f forms.Form) FormRow {
	row := FormRow{Form: f, Label: f.Status.Label(), PublishDate: forms.Date(f.PublishOn), CloseDate: forms.Date(f.CloseOn)}
	if f.IsScheduled(time.Now()) {
		row.Label = "Scheduled"
	}
	return row
}

func (s *Server) getForms(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v := &FormsView{Configured: s.forms.Enabled(), Notice: q.Get("notice"), New: q.Get("new") != ""}
	if v.Configured {
		ctx, cancel := s.areaCtx(r)
		defer cancel()
		if id := q.Get("id"); id != "" {
			f, err := s.forms.Get(ctx, id)
			if err != nil {
				v.Notice = areaErr(err)
			} else {
				row := rowOf(*f)
				v.Form, v.Questions = &row, forms.QuestionsText(f.Questions)
				v.Headings = map[string]string{}
				for _, qq := range f.Questions {
					v.Headings[qq.ID] = qq.Headline
					v.Order = append(v.Order, qq.ID)
					if len(qq.Keys) > 0 {
						v.Quiz++
					}
				}
				if q.Get("results") != "" {
					if v.Results, err = s.forms.Results(ctx, id); err != nil {
						v.Notice = areaErr(err)
					}
				}
			}
		} else if !v.New {
			list, err := s.forms.Forms(ctx)
			if err != nil {
				v.Notice = areaErr(err)
			}
			hid := s.remote.Hidden(ctx, auth.From(r.Context()).OrgID, remotearchive.KindForm)
			for _, f := range list {
				if hid[f.ID] {
					continue
				}
				v.Forms = append(v.Forms, rowOf(f))
			}
		}
	}
	s.render(w, r, "forms", page{Title: "Forms", FormsArea: v})
}

func (s *Server) formsAct(w http.ResponseWriter, r *http.Request, back url.Values, done string, act func(ctx context.Context) error) {
	if !s.forms.Enabled() {
		s.fail(w, r, http.StatusNotFound, "Forms is not set up on this installation")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	ctx, cancel := s.areaCtx(r)
	defer cancel()
	areaBack(w, r, "/forms", back, done, act(ctx))
}

func (s *Server) postFormsSave(w http.ResponseWriter, r *http.Request) {
	id := r.FormValue("id")
	s.formsAct(w, r, url.Values{}, "Saved.", func(ctx context.Context) error {
		in := forms.Input{Name: strings.TrimSpace(r.FormValue("name")), Questions: forms.ParseQuestions(r.FormValue("questions"))}
		if len(in.Questions) == 0 {
			return errors.New("a form needs at least one question")
		}
		if id == "" {
			_, err := s.forms.Create(ctx, in)
			return err
		}
		return s.forms.Update(ctx, id, in)
	})
}

func (s *Server) postFormsStatus(w http.ResponseWriter, r *http.Request) {
	st := forms.Status(r.FormValue("status"))
	s.formsAct(w, r, url.Values{}, "Done.", func(ctx context.Context) error {
		switch st {
		case forms.InProgress, forms.Paused, forms.Completed, forms.Draft:
			return s.forms.SetStatus(ctx, r.PathValue("id"), st)
		}
		return errors.New("choose publish, pause, close or draft")
	})
}

func (s *Server) postFormsSchedule(w http.ResponseWriter, r *http.Request) {
	s.formsAct(w, r, url.Values{"id": {r.PathValue("id")}}, "Scheduled.", func(ctx context.Context) error {
		return s.forms.Schedule(ctx, r.PathValue("id"), strings.TrimSpace(r.FormValue("publish_on")), strings.TrimSpace(r.FormValue("close_on")))
	})
}

// archiveRemote is what Delete means for an item kept in another app: it is paused or unpublished there and recorded, never
// deleted, so it can be restored exactly as it was.
func (s *Server) archiveRemote(ctx context.Context, r *http.Request, kind string) error {
	if s.remote == nil {
		return errors.New("archiving is not set up on this installation")
	}
	id := auth.From(r.Context())
	_, err := s.remote.Archive(ctx, id.OrgID, id.PrincipalID, kind, r.PathValue("id"))
	return err
}

func (s *Server) postFormsDelete(w http.ResponseWriter, r *http.Request) {
	s.formsAct(w, r, url.Values{}, "Archived.", func(ctx context.Context) error {
		return s.archiveRemote(ctx, r, remotearchive.KindForm)
	})
}

// ---- Social ---------------------------------------------------------------------------------------------------------

// SocialView is the Social page.
type SocialView struct {
	Configured bool
	Notice     string
	Channels   []social.Channel
	Posts      []social.Post
	Metrics    []social.Metric
	Channel    string // the channel whose numbers are shown
	// Tab is posts, activity or media. The publishing app allows about thirty requests an hour, so activity and media are
	// read only when asked for.
	Tab           string
	Post          string // the post whose numbers are shown
	PostMetrics   []social.Metric
	Notifications []social.Notification
	Media         []social.Media
	// LinkPages are the pages of our four sites the composer offers to link, the best match for the words first.
	LinkPages []social.SitePage
	// MediaOff is true when the publishing app has no media library to read or add to, so the tab says so and offers no form.
	MediaOff bool
}

func (s *Server) getSocial(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v := &SocialView{Configured: s.social.Enabled(), Notice: q.Get("notice"), Channel: q.Get("channel"), Tab: q.Get("tab"), Post: q.Get("post"), LinkPages: social.SitePages()}
	if v.Tab != "activity" && v.Tab != "media" {
		v.Tab = "posts"
	}
	if v.Configured {
		ctx, cancel := s.areaCtx(r)
		defer cancel()
		var err error
		if v.Channels, err = s.social.Channels(ctx); err != nil {
			v.Notice = areaErr(err)
		} else if v.Posts, err = s.social.Posts(ctx, time.Now().AddDate(0, 0, -30), time.Now().AddDate(0, 0, 90)); err != nil {
			v.Notice = areaErr(err)
		} else {
			hid := s.remote.Hidden(ctx, auth.From(r.Context()).OrgID, remotearchive.KindPost)
			kept := v.Posts[:0]
			for _, p := range v.Posts {
				if !hid[p.ID] {
					kept = append(kept, p)
				}
			}
			v.Posts = kept
		}
		if v.Channel != "" && err == nil {
			if v.Metrics, err = s.social.Analytics(ctx, v.Channel, 30); err != nil {
				v.Notice = areaErr(err)
			}
		}
		if v.Post != "" && err == nil {
			if v.PostMetrics, err = s.social.PostAnalytics(ctx, v.Post, 30); err != nil {
				v.Notice = areaErr(err)
			}
		}
		switch v.Tab {
		case "activity":
			if v.Notifications, err = s.social.Notifications(ctx, 0); err != nil {
				v.Notice = areaErr(err)
			}
		case "media":
			if v.Media, err = s.social.MediaLibrary(ctx, q.Get("q"), 1); errors.Is(err, social.ErrNotOffered) {
				v.MediaOff = true
			} else if err != nil {
				v.Notice = areaErr(err)
			}
		}
	}
	s.render(w, r, "social", page{Title: "Social", SocialArea: v})
}

func (s *Server) postSocialPost(w http.ResponseWriter, r *http.Request) {
	if !s.social.Enabled() {
		s.fail(w, r, http.StatusNotFound, "Social is not set up on this installation")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	ctx, cancel := s.areaCtx(r)
	defer cancel()
	all, err := s.social.Channels(ctx)
	if err != nil {
		areaBack(w, r, "/social", nil, "", err)
		return
	}
	chosen := map[string]bool{}
	for _, id := range r.Form["channel"] {
		chosen[id] = true
	}
	d := social.Draft{Content: strings.TrimSpace(r.FormValue("content"))}
	for _, c := range all {
		if chosen[c.ID] && !c.Disabled {
			d.Channels = append(d.Channels, c)
		}
	}
	switch r.FormValue("when") {
	case "now":
		d.Now = true
	case "draft":
		d.Save = true
	default:
		if t, err := time.ParseInLocation("2006-01-02T15:04", r.FormValue("at"), time.UTC); err == nil {
			d.When = t.Format("2006-01-02T15:04:05.000Z")
		}
	}
	areaBack(w, r, "/social", nil, "Saved.", s.social.Create(ctx, d))
}

func (s *Server) postSocialDelete(w http.ResponseWriter, r *http.Request) {
	if !s.social.Enabled() {
		s.fail(w, r, http.StatusNotFound, "Social is not set up on this installation")
		return
	}
	ctx, cancel := s.areaCtx(r)
	defer cancel()
	areaBack(w, r, "/social", nil, "Archived.", s.archiveRemote(ctx, r, remotearchive.KindPost))
}

// ---- contacts: the people the emails go to ----

func (s *Server) postMarketingContact(w http.ResponseWriter, r *http.Request) {
	s.marketingAct(w, r, "contacts", "Saved.", func(ctx context.Context) error {
		in := mautic.ContactInput{First: strings.TrimSpace(r.FormValue("first")), Last: strings.TrimSpace(r.FormValue("last")),
			Email: strings.TrimSpace(r.FormValue("email")), Company: strings.TrimSpace(r.FormValue("company")), Tags: tagList(r.FormValue("tags"))}
		if in.Email == "" {
			return errors.New("a contact needs an email address")
		}
		_, err := s.marketing.SaveContact(ctx, intOf(r.FormValue("id")), in)
		return err
	})
}

func (s *Server) postMarketingContactDelete(w http.ResponseWriter, r *http.Request) {
	s.marketingAct(w, r, "contacts", "Archived.", func(ctx context.Context) error {
		return s.archiveRemote(ctx, r, remotearchive.KindContact)
	})
}

// postMarketingContactDNC marks a contact do not email, or takes the mark off.
func (s *Server) postMarketingContactDNC(w http.ResponseWriter, r *http.Request) {
	on := r.FormValue("on") == "1"
	done := "Taken off the do not email list."
	if on {
		done = "Marked do not email."
	}
	s.marketingAct(w, r, "contacts", done, func(ctx context.Context) error {
		return s.marketing.SetDoNotEmail(ctx, intOf(r.PathValue("id")), on, "marked in Hearth")
	})
}

func (s *Server) postMarketingContactSegment(w http.ResponseWriter, r *http.Request) {
	add := r.FormValue("do") != "remove"
	done := "Removed from the segment."
	if add {
		done = "Added to the segment."
	}
	s.marketingAct(w, r, "contacts", done, func(ctx context.Context) error {
		seg := intOf(r.FormValue("segment"))
		if seg == 0 {
			return errors.New("choose a segment")
		}
		if add {
			return s.marketing.SegmentAdd(ctx, seg, intOf(r.PathValue("id")))
		}
		return s.marketing.SegmentRemove(ctx, seg, intOf(r.PathValue("id")))
	})
}

// postMarketingContactSend sends one email to one contact now: the way to try an email on a test address.
func (s *Server) postMarketingContactSend(w http.ResponseWriter, r *http.Request) {
	s.marketingAct(w, r, "contacts", "Sent to this contact.", func(ctx context.Context) error {
		email := intOf(r.FormValue("email"))
		if email == 0 {
			return errors.New("choose the email to send")
		}
		return s.marketing.SendEmailTo(ctx, email, intOf(r.PathValue("id")))
	})
}

// postMarketingEmailTest sends an email to an address as a test, finding the contact or making one for it first.
func (s *Server) postMarketingEmailTest(w http.ResponseWriter, r *http.Request) {
	s.marketingAct(w, r, "emails", "Test sent.", func(ctx context.Context) error {
		addr := strings.TrimSpace(r.FormValue("to"))
		if !strings.Contains(addr, "@") {
			return errors.New("type the address to send the test to")
		}
		if err := s.marketing.RefuseAddress(ctx, addr); err != nil {
			return err
		}
		ct, err := s.marketing.FindContactByEmail(ctx, addr)
		if err != nil {
			return err
		}
		var id int64
		if ct != nil {
			id = ct.ID
		} else if id, err = s.marketing.SaveContact(ctx, 0, mautic.ContactInput{Email: addr, Tags: []string{"hearth-test"}}); err != nil {
			return err
		}
		return s.marketing.SendEmailTo(ctx, intOf(r.PathValue("id")), id)
	})
}

// tagList splits "a, b" into tags, dropping blanks.
func tagList(raw string) []string {
	var out []string
	for _, t := range strings.Split(raw, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// postSocialStatus moves a post between a draft and the schedule.
func (s *Server) postSocialStatus(w http.ResponseWriter, r *http.Request) {
	if !s.social.Enabled() {
		s.fail(w, r, http.StatusNotFound, "Social is not set up on this installation")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	ctx, cancel := s.areaCtx(r)
	defer cancel()
	to := r.FormValue("to")
	done := "Back to a draft."
	if to == "schedule" {
		done = "Scheduled for the date it holds."
	}
	areaBack(w, r, "/social", nil, done, s.social.SetStatus(ctx, r.PathValue("id"), to))
}

// postSocialUpload puts a file from a web address into the media library.
func (s *Server) postSocialUpload(w http.ResponseWriter, r *http.Request) {
	if !s.social.Enabled() {
		s.fail(w, r, http.StatusNotFound, "Social is not set up on this installation")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.fail(w, r, http.StatusBadRequest, "malformed form")
		return
	}
	ctx, cancel := s.areaCtx(r)
	defer cancel()
	_, err := s.social.UploadFromURL(ctx, r.FormValue("url"))
	areaBack(w, r, "/social", url.Values{"tab": {"media"}}, "Added to the media library.", err)
}

// postFormsResponseDelete removes one person's answers.
func (s *Server) postFormsResponseDelete(w http.ResponseWriter, r *http.Request) {
	if !s.forms.Enabled() {
		s.fail(w, r, http.StatusNotFound, "Forms is not set up on this installation")
		return
	}
	ctx, cancel := s.areaCtx(r)
	defer cancel()
	areaBack(w, r, "/forms", url.Values{"id": {r.PathValue("id")}, "results": {"1"}}, "Answers deleted.", s.forms.DeleteResponse(ctx, r.PathValue("rid")))
}

// getFormsCSV downloads every answer to a form as a spreadsheet, one column per question.
func (s *Server) getFormsCSV(w http.ResponseWriter, r *http.Request) {
	if !s.forms.Enabled() {
		s.fail(w, r, http.StatusNotFound, "Forms is not set up on this installation")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	f, err := s.forms.Get(ctx, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, areaErr(err))
		return
	}
	rs, err := s.forms.AllResponses(ctx, f.ID)
	if err != nil {
		s.fail(w, r, http.StatusBadGateway, areaErr(err))
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="answers.csv"`)
	cw := csv.NewWriter(w)
	head := []string{"When", "Finished"}
	quiz := 0
	for _, q := range f.Questions {
		head = append(head, safeCell(q.Headline))
		if len(q.Keys) > 0 {
			quiz++
		}
	}
	if quiz > 0 {
		head = append(head, fmt.Sprintf("Score (of %d)", quiz))
	}
	_ = cw.Write(head)
	for _, resp := range rs {
		row := []string{resp.Created, fmt.Sprint(resp.Finished)}
		for _, q := range f.Questions {
			row = append(row, safeCell(answerText(resp.Answers[q.ID])))
		}
		if quiz > 0 {
			sc := ""
			if resp.Score != nil {
				sc = fmt.Sprint(*resp.Score)
			}
			row = append(row, sc)
		}
		_ = cw.Write(row)
	}
	cw.Flush()
}

func answerText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = fmt.Sprint(e)
		}
		return strings.Join(parts, ", ")
	}
	return fmt.Sprint(v)
}

// withoutArchived drops the rows whose id is archived.
func withoutArchived[T any](rows []T, hidden map[string]bool, id func(T) int64) []T {
	if len(hidden) == 0 {
		return rows
	}
	out := make([]T, 0, len(rows))
	for _, r := range rows {
		if !hidden[strconv.FormatInt(id(r), 10)] {
			out = append(out, r)
		}
	}
	return out
}
