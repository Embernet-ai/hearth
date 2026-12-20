package notify_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/calendar"
	"github.com/Embernet-ai/hearth/internal/push"
	"github.com/Embernet-ai/hearth/internal/web"
)

type pushLog struct {
	mu   sync.Mutex
	sent []push.Message
}

func (p *pushLog) Notify(_ context.Context, m push.Message) {
	p.mu.Lock()
	p.sent = append(p.sent, m)
	p.mu.Unlock()
}

// An invitation, a change, a cancel and a guest's answer each reach the person by the inbox, by push, and by mail the way they asked to be
// told, through the same path the page uses.
func TestCalendarInvitationsReachTheInboxPushAndMail(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	pusher := &pushLog{}
	f.svc.SetPusher(pusher)
	f.svc.SetEmailer(f.fan.EmailNow)

	ser := calendar.NewSeries(f.pools.Web, nil)
	att := calendar.NewAttendees(f.pools.Web, ser).WithNotifier(web.NewCalendarNotifier(f.svc))
	store := calendar.WithGuests(calendar.WithSeries(calendar.New(f.pools.Web), ser), att)
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM calendar_attendees WHERE org_id=$1`, `DELETE FROM calendar_events WHERE org_id=$1`} {
			_, _ = f.pools.Web.Exec(context.Background(), q, f.org)
		}
	})

	start := time.Now().Add(48 * time.Hour).Truncate(time.Hour)
	made, err := store.Create(ctx, f.org, f.alice, calendar.Params{Title: "Plant walk", Place: "Dock 2", StartsAt: start, EndsAt: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	reasons := func(who string) (out []string) {
		rows, _ := f.svc.Inbox(ctx, who, false, 50)
		for i := len(rows) - 1; i >= 0; i-- {
			out = append(out, rows[i].Reason+": "+rows[i].Sentence())
		}
		return out
	}
	step := func(name string, mails, pushes int) {
		t.Helper()
		f.drain(t)
		if len(f.mail.sent) != mails {
			t.Errorf("%s: %d emails, want %d", name, len(f.mail.sent), mails)
		}
		if len(pusher.sent) != pushes {
			t.Errorf("%s: %d pushes, want %d", name, len(pusher.sent), pushes)
		}
	}

	// invite
	if _, err := att.Invite(ctx, f.org, f.alice, f.alice, made.ID, calendar.Entry{Title: "Plant walk", StartsAt: start, Place: "Dock 2"}, []string{f.bob}); err != nil {
		t.Fatal(err)
	}
	step("invite", 1, 1)
	if r := reasons(f.bob); len(r) != 1 || !strings.HasPrefix(r[0], "invited: Alice invited you to Plant walk") {
		t.Fatalf("Bob's inbox: %v", r)
	}
	if m := f.mail.sent[0]; m.to == "" || !strings.Contains(m.body, "Plant walk") || !strings.Contains(m.body, "/calendar?event="+made.ID) {
		t.Errorf("the invitation email: %+v", m)
	}
	if pusher.sent[0].PrincipalID != f.bob || !strings.Contains(pusher.sent[0].Body, "invited you to Plant walk") {
		t.Errorf("the invitation push: %+v", pusher.sent[0])
	}

	// change
	later := start.Add(2 * time.Hour)
	if err := store.(calendar.Updater).Update(ctx, f.org, f.alice, made.ID, calendar.Params{Title: "Plant walk", Place: "Dock 5", StartsAt: later, EndsAt: later.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	step("change", 2, 2)
	if r := reasons(f.bob); len(r) != 2 || !strings.Contains(r[1], "Alice changed Plant walk (now ") {
		t.Fatalf("Bob's inbox after the change: %v", r)
	}
	if !strings.Contains(f.mail.sent[1].body, "Dock 5") {
		t.Errorf("the change email does not say where: %q", f.mail.sent[1].body)
	}

	// answer: the organizer hears from the guest
	if err := att.Respond(ctx, f.org, f.bob, made.ID, "yes"); err != nil {
		t.Fatal(err)
	}
	step("answer", 3, 3)
	if r := reasons(f.alice); len(r) != 1 || !strings.Contains(r[0], "Bob answered Plant walk: yes") {
		t.Fatalf("Alice's inbox: %v", r)
	}
	if pusher.sent[2].PrincipalID != f.alice {
		t.Errorf("the answer push went to %s", pusher.sent[2].PrincipalID)
	}

	// cancel
	if err := store.Delete(ctx, f.org, f.alice, made.ID); err != nil {
		t.Fatal(err)
	}
	step("cancel", 4, 4)
	if r := reasons(f.bob); len(r) != 3 || !strings.Contains(r[2], "Alice cancelled Plant walk") {
		t.Fatalf("Bob's inbox after the cancel: %v", r)
	}
	if !strings.Contains(f.mail.sent[3].subject, "cancelled") {
		t.Errorf("the cancel email subject: %q", f.mail.sent[3].subject)
	}

	// nobody is told about their own action
	if r := reasons(f.alice); len(r) != 1 {
		t.Errorf("the organizer was told about their own changes: %v", r)
	}
}
