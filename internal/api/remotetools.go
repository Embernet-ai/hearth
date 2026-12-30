package api

// Forms, marketing and social as tools: what the Forms, Marketing and Social pages do, through the
// same clients the pages use. Archiving and restoring what lives there is in apptools.go, through
// remotearchive; nothing here deletes. An archived item is left out of every list.

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Embernet-ai/hearth/internal/agents"
	"github.com/Embernet-ai/hearth/internal/blocklist"
	"github.com/Embernet-ai/hearth/internal/forms"
	"github.com/Embernet-ai/hearth/internal/mautic"
	"github.com/Embernet-ai/hearth/internal/remotearchive"
	"github.com/Embernet-ai/hearth/internal/social"
)

// FormsClient is the forms app as the tools use it.
type FormsClient interface {
	Enabled() bool
	Forms(ctx context.Context) ([]forms.Form, error)
	Get(ctx context.Context, id string) (*forms.Form, error)
	Create(ctx context.Context, in forms.Input) (string, error)
	Update(ctx context.Context, id string, in forms.Input) error
	Results(ctx context.Context, formID string) (*forms.Results, error)
}

// SocialClient is the social app as the tools use it.
type SocialClient interface {
	Enabled() bool
	Channels(ctx context.Context) ([]social.Channel, error)
	Posts(ctx context.Context, from, to time.Time) ([]social.Post, error)
	Create(ctx context.Context, d social.Draft) error
}

// MarketingClient is the marketing app as the tools use it.
type MarketingClient interface {
	Emails(ctx context.Context, search string, limit, start int) ([]mautic.Email, int, error)
	SaveEmail(ctx context.Context, id int64, in mautic.EmailInput) (int64, error)
	Campaigns(ctx context.Context, search string, limit, start int) ([]mautic.Campaign, int, error)
	SaveCampaign(ctx context.Context, id int64, in mautic.CampaignInput) (int64, error)
	SegmentList(ctx context.Context) ([]mautic.Segment, error)
	SaveSegment(ctx context.Context, id int64, name, alias, description string, published bool) (int64, error)
	Contacts(ctx context.Context, search string, limit, start int) ([]mautic.Contact, int, error)
	SaveContact(ctx context.Context, id int64, in mautic.ContactInput) (int64, error)
}

// WithFormsApp, WithSocialApp and WithMarketingApp switch those tools on. A nil client leaves them off.
func (s *Service) WithFormsApp(c FormsClient) *Service         { s.formsApp = c; return s }
func (s *Service) WithSocialApp(c SocialClient) *Service       { s.socialApp = c; return s }
func (s *Service) WithMarketingApp(c MarketingClient) *Service { s.marketingApp = c; return s }

func int64Arg(a map[string]any, k string) int64 {
	n, _ := argInt(a, k)
	return int64(n)
}

func idList(a map[string]any, k string) []int64 {
	var out []int64
	for _, v := range argStrs(a, k) {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func (s *Service) hidden(ctx context.Context, c *agents.Caller, kind string) map[string]bool {
	if s.remote == nil {
		return map[string]bool{}
	}
	return s.remote.Hidden(ctx, c.OrgID, kind)
}

func questionsOf(a map[string]any) []forms.Question {
	raw, _ := a["questions"].([]any)
	var out []forms.Question
	for _, x := range raw {
		m, _ := x.(map[string]any)
		q := forms.Question{Type: argStr(m, "type"), Headline: argStr(m, "headline"), Required: m["required"] == true, Choices: argStrs(m, "choices")}
		if q.Type == "" {
			q.Type = "openText"
		}
		out = append(out, q)
	}
	return out
}

var questionSchema = map[string]any{"type": "array", "description": "Questions, in order.", "items": map[string]any{"type": "object", "properties": map[string]any{
	"headline": p("string", "The question."), "type": p("string", "openText (default), multipleChoiceSingle, multipleChoiceMulti, rating or nps."),
	"required": p("boolean", ""), "choices": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "For the multiple choice types."}}}}

func (s *Service) formsTools() []appTool {
	return []appTool{
		{name: "forms_list", desc: "List the forms (surveys) with their state. Archived forms are left out; list_archived shows them.",
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				rows, err := s.formsApp.Forms(ctx)
				if err != nil {
					return "", err
				}
				hid := s.hidden(ctx, c, remotearchive.KindForm)
				var b strings.Builder
				for _, f := range rows {
					if !hid[f.ID] {
						fmt.Fprintf(&b, "- %s [%s] id=%s\n", f.Name, f.Status, f.ID)
					}
				}
				if b.Len() == 0 {
					return "No forms.", nil
				}
				return b.String(), nil
			}},
		{name: "forms_responses", desc: "How many people answered a form, and their most recent answers (up to 200).",
			props: map[string]any{"id": p("string", "The form id.")}, required: []string{"id"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				r, err := s.formsApp.Results(ctx, argStr(a, "id"))
				if err != nil {
					return "", err
				}
				var b strings.Builder
				fmt.Fprintf(&b, "%d responses, %d finished.\n", r.Total, r.Finished)
				for _, x := range r.Responses {
					fmt.Fprintf(&b, "- %s finished=%v %v\n", x.Created, x.Finished, x.Answers)
				}
				return b.String(), nil
			}},
		{name: "forms_create", write: true, desc: "Make a form with its questions. It starts as a draft unless status says otherwise (draft or inProgress).",
			props: map[string]any{"name": p("string", "The form's name."), "questions": questionSchema, "status": p("string", "Optional. draft (default) or inProgress."),
				"publish_on": p("string", "Optional. YYYY-MM-DD to go live."), "close_on": p("string", "Optional. YYYY-MM-DD to close.")},
			required: []string{"name"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				st := forms.Status(argStr(a, "status"))
				if st == "" {
					st = forms.Draft
				}
				id, err := s.formsApp.Create(ctx, forms.Input{Name: argStr(a, "name"), Questions: questionsOf(a), Status: st, PublishOn: argStr(a, "publish_on"), CloseOn: argStr(a, "close_on")})
				if err != nil {
					return "", err
				}
				return "Made form " + argStr(a, "name") + ", id " + id + ".", nil
			}},
		{name: "forms_update", write: true, desc: "Change only what is named on a form: its name, questions (the whole list), state (draft, inProgress, paused, completed) or dates. To take a form away use archive; nothing is deleted.",
			props: map[string]any{"id": p("string", "The form id."), "name": p("string", ""), "questions": questionSchema, "status": p("string", ""),
				"publish_on": p("string", ""), "close_on": p("string", "")},
			required: []string{"id"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				cur, err := s.formsApp.Get(ctx, argStr(a, "id"))
				if err != nil {
					return "", userError("forms_update: no such form")
				}
				if s.hidden(ctx, c, remotearchive.KindForm)[cur.ID] {
					return "", userError("forms_update: that form is archived; restore it first")
				}
				in := forms.Input{Name: cur.Name, Questions: cur.Questions, Status: cur.Status, PublishOn: cur.PublishOn, CloseOn: cur.CloseOn}
				if v := argStr(a, "name"); v != "" {
					in.Name = v
				}
				if _, ok := a["questions"]; ok {
					in.Questions = questionsOf(a)
				}
				if v := argStr(a, "status"); v != "" {
					in.Status = forms.Status(v)
				}
				if v, ok := a["publish_on"]; ok {
					in.PublishOn, _ = v.(string)
				}
				if v, ok := a["close_on"]; ok {
					in.CloseOn, _ = v.(string)
				}
				if err := s.formsApp.Update(ctx, cur.ID, in); err != nil {
					return "", err
				}
				return "Changed form " + in.Name + ".", nil
			}},
	}
}

func (s *Service) socialTools() []appTool {
	return []appTool{
		{name: "social_channels", desc: "The connected social accounts, with their ids.",
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				rows, err := s.socialApp.Channels(ctx)
				if err != nil {
					return "", err
				}
				var b strings.Builder
				for _, ch := range rows {
					fmt.Fprintf(&b, "- %s (%s) id=%s disabled=%v\n", ch.Name, ch.Kind, ch.ID, ch.Disabled)
				}
				if b.Len() == 0 {
					return "No accounts connected.", nil
				}
				return b.String(), nil
			}},
		{name: "social_posts", desc: "Social posts from 30 days back to 90 days ahead, with their state. Archived posts are left out.",
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				rows, err := s.socialApp.Posts(ctx, time.Now().AddDate(0, 0, -30), time.Now().AddDate(0, 0, 90))
				if err != nil {
					return "", err
				}
				hid := s.hidden(ctx, c, remotearchive.KindPost)
				var b strings.Builder
				for _, p := range rows {
					if !hid[p.ID] {
						fmt.Fprintf(&b, "- [%s] %s on %s %s id=%s\n", p.State, strings.ReplaceAll(p.Content, "\n", " "), p.Channel.Name, p.PublishDate, p.ID)
					}
				}
				if b.Len() == 0 {
					return "No posts.", nil
				}
				return b.String(), nil
			}},
		{name: "social_create", write: true, desc: "Make a post on one or more channels: as a draft (save), scheduled (when), or published now (now). Publishing now is public and cannot be taken back by archive.",
			props: map[string]any{"content": p("string", "The words."), "channel_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Channel ids from social_channels."},
				"when": p("string", "ISO 8601 time to publish."), "now": p("boolean", "Publish immediately."), "save": p("boolean", "Keep as a draft.")},
			required: []string{"content", "channel_ids"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				all, err := s.socialApp.Channels(ctx)
				if err != nil {
					return "", err
				}
				var chosen []social.Channel
				for _, id := range argStrs(a, "channel_ids") {
					found := false
					for _, ch := range all {
						if ch.ID == id {
							chosen, found = append(chosen, ch), true
						}
					}
					if !found {
						return "", userError("social_create: no channel " + id)
					}
				}
				if err := s.socialApp.Create(ctx, social.Draft{Content: argStr(a, "content"), Channels: chosen, When: argStr(a, "when"), Now: a["now"] == true, Save: a["save"] == true}); err != nil {
					if errors.Is(err, social.ErrNoSiteLink) {
						return "", userError("social_create: " + strings.TrimPrefix(err.Error(), "social: "))
					}
					return "", err
				}
				return fmt.Sprintf("Made the post on %d channel(s).", len(chosen)), nil
			}},
	}
}

func (s *Service) marketingTools() []appTool {
	return []appTool{
		{name: "marketing_emails", desc: "List marketing emails with their state and ids. Archived ones are left out.", props: map[string]any{"search": p("string", "Optional.")},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				rows, _, err := s.marketingApp.Emails(ctx, argStr(a, "search"), 100, 0)
				if err != nil {
					return "", err
				}
				hid := s.hidden(ctx, c, remotearchive.KindEmail)
				var b strings.Builder
				for _, e := range rows {
					if !hid[strconv.FormatInt(e.ID, 10)] {
						fmt.Fprintf(&b, "- %s [%s, published=%v] id=%d subject=%q sent=%d\n", e.Name, e.Type, e.Published, e.ID, e.Subject, e.Sent)
					}
				}
				if b.Len() == 0 {
					return "No emails.", nil
				}
				return b.String(), nil
			}},
		{name: "marketing_email_save", write: true, desc: "Make a marketing email (no id) or change one (id). Sending is not here: this saves it, published or not.",
			props: map[string]any{"id": p("integer", "Optional. Omit to make a new one."), "name": p("string", ""), "subject": p("string", ""), "html": p("string", "The body."),
				"type": p("string", "template (sent by a campaign) or list (sent to segments)."), "published": p("boolean", ""), "segments": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Segment ids, for a list email."}},
			required: []string{"name"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				id, err := s.marketingApp.SaveEmail(ctx, int64Arg(a, "id"), mautic.EmailInput{Name: argStr(a, "name"), Subject: argStr(a, "subject"), Type: argStr(a, "type"),
					HTML: argStr(a, "html"), Published: a["published"] == true, Segments: idList(a, "segments")})
				if err != nil {
					return "", err
				}
				return "Saved email " + argStr(a, "name") + ", id " + strconv.FormatInt(id, 10) + ".", nil
			}},
		{name: "marketing_campaigns", desc: "List campaigns with their state and ids. Archived ones are left out.",
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				rows, _, err := s.marketingApp.Campaigns(ctx, "", 100, 0)
				if err != nil {
					return "", err
				}
				hid := s.hidden(ctx, c, remotearchive.KindCampaign)
				var b strings.Builder
				for _, x := range rows {
					if !hid[strconv.FormatInt(x.ID, 10)] {
						fmt.Fprintf(&b, "- %s [published=%v] id=%d\n", x.Name, x.Published, x.ID)
					}
				}
				if b.Len() == 0 {
					return "No campaigns.", nil
				}
				return b.String(), nil
			}},
		{name: "marketing_campaign_save", write: true, desc: "Make a campaign (no id) or change one (id): one email sent to everybody in its segments, some days after they join.",
			props: map[string]any{"id": p("integer", "Optional."), "name": p("string", ""), "description": p("string", ""), "published": p("boolean", ""),
				"segments": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Segment ids."}, "email_id": p("integer", "The email it sends."), "delay_days": p("integer", "Days after joining.")},
			required: []string{"name"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				days, _ := argInt(a, "delay_days")
				id, err := s.marketingApp.SaveCampaign(ctx, int64Arg(a, "id"), mautic.CampaignInput{Name: argStr(a, "name"), Description: argStr(a, "description"),
					Published: a["published"] == true, Segments: idList(a, "segments"), EmailID: int64Arg(a, "email_id"), DelayDays: days})
				if err != nil {
					return "", err
				}
				return "Saved campaign " + argStr(a, "name") + ", id " + strconv.FormatInt(id, 10) + ".", nil
			}},
		{name: "marketing_segments", desc: "List segments with how many people are in each and their ids. Archived ones are left out.",
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				rows, err := s.marketingApp.SegmentList(ctx)
				if err != nil {
					return "", err
				}
				hid := s.hidden(ctx, c, remotearchive.KindSegment)
				var b strings.Builder
				for _, x := range rows {
					if !hid[strconv.FormatInt(x.ID, 10)] {
						fmt.Fprintf(&b, "- %s [published=%v] %d people id=%d\n", x.Name, x.Published, x.Contacts, x.ID)
					}
				}
				if b.Len() == 0 {
					return "No segments.", nil
				}
				return b.String(), nil
			}},
		{name: "marketing_segment_save", write: true, desc: "Make a segment (no id) or change its name, description and published flag.",
			props:    map[string]any{"id": p("integer", "Optional."), "name": p("string", ""), "alias": p("string", "For a new one."), "description": p("string", ""), "published": p("boolean", "")},
			required: []string{"name"},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				alias := argStr(a, "alias")
				if alias == "" {
					alias = strings.ToLower(strings.ReplaceAll(argStr(a, "name"), " ", "-"))
				}
				id, err := s.marketingApp.SaveSegment(ctx, int64Arg(a, "id"), argStr(a, "name"), alias, argStr(a, "description"), a["published"] != false)
				if err != nil {
					return "", err
				}
				return "Saved segment " + argStr(a, "name") + ", id " + strconv.FormatInt(id, 10) + ".", nil
			}},
		{name: "marketing_contacts", desc: "Find the people the marketing emails go to: by name, address, or tag:vip. Archived people are left out.", props: map[string]any{"search": p("string", "Optional.")},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				rows, total, err := s.marketingApp.Contacts(ctx, argStr(a, "search"), 50, 0)
				if err != nil {
					return "", err
				}
				var b strings.Builder
				fmt.Fprintf(&b, "%d people.\n", total)
				hid := s.hidden(ctx, c, remotearchive.KindContact)
				for _, x := range rows {
					if hid[strconv.FormatInt(x.ID, 10)] {
						continue
					}
					fmt.Fprintf(&b, "- %s <%s> id=%d do_not_email=%v\n", x.Name(), x.Email, x.ID, x.DoNotEmail)
				}
				return b.String(), nil
			}},
		{name: "marketing_contact_save", write: true, desc: "Add a person (no id) or change one (id).",
			props: map[string]any{"id": p("integer", "Optional."), "first": p("string", ""), "last": p("string", ""), "email": p("string", ""), "company": p("string", ""),
				"tags": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}},
			run: func(s *Service, ctx context.Context, c *agents.Caller, a map[string]any) (string, error) {
				in := mautic.ContactInput{First: argStr(a, "first"), Last: argStr(a, "last"), Email: argStr(a, "email"), Company: argStr(a, "company")}
				if _, ok := a["tags"]; ok {
					in.Tags = argStrs(a, "tags")
				}
				id, err := s.marketingApp.SaveContact(ctx, int64Arg(a, "id"), in)
				if err != nil {
					return "", err
				}
				note := ""
				if s.blocks != nil {
					if berr := s.blocks.CheckEmails(ctx, c.OrgID, in.Email); berr != nil && blocklist.IsBlocked(berr) {
						note = " " + berr.Error() + " They are kept here marked do not contact."
					}
				}
				return "Saved contact, id " + strconv.FormatInt(id, 10) + "." + note, nil
			}},
	}
}
