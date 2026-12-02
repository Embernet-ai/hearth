package api_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/forms"
	"github.com/Embernet-ai/hearth/internal/mautic"
	"github.com/Embernet-ai/hearth/internal/social"
)

type appForms struct{ m map[string]*forms.Form }

func (f *appForms) Enabled() bool { return true }
func (f *appForms) Forms(context.Context) ([]forms.Form, error) {
	var out []forms.Form
	for _, x := range f.m {
		out = append(out, *x)
	}
	return out, nil
}
func (f *appForms) Get(_ context.Context, id string) (*forms.Form, error) {
	if x, ok := f.m[id]; ok {
		c := *x
		return &c, nil
	}
	return nil, errors.New("none")
}
func (f *appForms) Create(_ context.Context, in forms.Input) (string, error) {
	id := "f" + in.Name
	f.m[id] = &forms.Form{ID: id, Name: in.Name, Status: in.Status, Questions: in.Questions}
	return id, nil
}
func (f *appForms) Update(_ context.Context, id string, in forms.Input) error {
	f.m[id] = &forms.Form{ID: id, Name: in.Name, Status: in.Status, Questions: in.Questions, PublishOn: in.PublishOn, CloseOn: in.CloseOn}
	return nil
}
func (f *appForms) Results(context.Context, string) (*forms.Results, error) {
	return &forms.Results{Total: 3, Finished: 2}, nil
}

type appSocial struct{ made []social.Draft }

func (f *appSocial) Enabled() bool { return true }
func (f *appSocial) Channels(context.Context) ([]social.Channel, error) {
	return []social.Channel{{ID: "c1", Name: "Company page", Kind: "linkedin"}}, nil
}
func (f *appSocial) Posts(context.Context, time.Time, time.Time) ([]social.Post, error) {
	return []social.Post{{ID: "p1", Content: "hello", State: "QUEUE"}}, nil
}
func (f *appSocial) Create(_ context.Context, d social.Draft) error {
	f.made = append(f.made, d)
	return nil
}

type appMkt struct {
	emails map[int64]mautic.EmailInput
	next   int64
}

func (f *appMkt) Emails(context.Context, string, int, int) ([]mautic.Email, int, error) {
	var out []mautic.Email
	for id, e := range f.emails {
		out = append(out, mautic.Email{ID: id, Name: e.Name, Subject: e.Subject, Published: e.Published})
	}
	return out, len(out), nil
}
func (f *appMkt) SaveEmail(_ context.Context, id int64, in mautic.EmailInput) (int64, error) {
	if id == 0 {
		f.next++
		id = f.next
	}
	f.emails[id] = in
	return id, nil
}
func (f *appMkt) Campaigns(context.Context, string, int, int) ([]mautic.Campaign, int, error) {
	return nil, 0, nil
}
func (f *appMkt) SaveCampaign(context.Context, int64, mautic.CampaignInput) (int64, error) {
	return 9, nil
}
func (f *appMkt) SegmentList(context.Context) ([]mautic.Segment, error) { return nil, nil }
func (f *appMkt) SaveSegment(context.Context, int64, string, string, string, bool) (int64, error) {
	return 5, nil
}
func (f *appMkt) Contacts(context.Context, string, int, int) ([]mautic.Contact, int, error) {
	return []mautic.Contact{{ID: 1, First: "Dana", Email: "d@x.example"}}, 1, nil
}
func (f *appMkt) SaveContact(context.Context, int64, mautic.ContactInput) (int64, error) {
	return 7, nil
}

func TestFormsSocialAndMarketingTools(t *testing.T) {
	f := toolSetup(t)
	fm, so, mk := &appForms{m: map[string]*forms.Form{}}, &appSocial{}, &appMkt{emails: map[int64]mautic.EmailInput{}}
	f.svc.WithFormsApp(fm).WithSocialApp(so).WithMarketingApp(mk)
	f.tools = f.svc.AppTools()
	alice := f.caller(f.alice)

	names := map[string]bool{}
	for _, x := range f.tools.Tools(alice, false) {
		names[x.Name] = true
	}
	for _, n := range []string{"forms_list", "forms_responses", "social_channels", "social_posts", "marketing_emails", "marketing_contacts"} {
		if !names[n] {
			t.Errorf("%s is not offered to a reader", n)
		}
	}
	for _, n := range []string{"forms_create", "forms_update", "social_create", "marketing_email_save"} {
		if names[n] {
			t.Errorf("%s is offered to a reader", n)
		}
	}

	f.ok(alice, "forms_create", map[string]any{"name": "Safety", "questions": []any{map[string]any{"headline": "Any hazards?", "required": true}}})
	if got := f.ok(alice, "forms_list", map[string]any{}); !strings.Contains(got, "Safety") || !strings.Contains(got, "draft") {
		t.Errorf("forms_list: %s", got)
	}
	f.ok(alice, "forms_update", map[string]any{"id": "fSafety", "status": "inProgress"})
	if x := fm.m["fSafety"]; x.Status != forms.InProgress || len(x.Questions) != 1 || x.Name != "Safety" {
		t.Errorf("an update that named only the status changed other things: %+v", x)
	}
	f.refused(alice, "forms_update", map[string]any{"id": "nope", "status": "paused"})
	if got := f.ok(alice, "forms_responses", map[string]any{"id": "fSafety"}); !strings.Contains(got, "3 responses, 2 finished") {
		t.Errorf("forms_responses: %s", got)
	}

	f.ok(alice, "social_create", map[string]any{"content": "We are hiring", "channel_ids": []string{"c1"}, "save": true})
	if len(so.made) != 1 || !so.made[0].Save || so.made[0].Channels[0].Kind != "linkedin" {
		t.Errorf("social_create sent %+v", so.made)
	}
	f.refused(alice, "social_create", map[string]any{"content": "x", "channel_ids": []string{"nope"}, "save": true})

	out := f.ok(alice, "marketing_email_save", map[string]any{"name": "News", "subject": "Hi", "published": false})
	if !strings.Contains(out, "id 1") || mk.emails[1].Subject != "Hi" {
		t.Errorf("marketing_email_save: %s %+v", out, mk.emails)
	}
	if got := f.ok(alice, "marketing_emails", map[string]any{}); !strings.Contains(got, "News") {
		t.Errorf("marketing_emails: %s", got)
	}
	if got := f.ok(alice, "marketing_contacts", map[string]any{}); !strings.Contains(got, "d@x.example") {
		t.Errorf("marketing_contacts: %s", got)
	}
}
