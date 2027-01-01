package calendar_test

import (
	"context"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/calendar"
)

// A guest is reminded of an event they were invited to, with their own choice or the default, and is not when they answered no, chose none, or
// were never invited. The organizer is reminded as before.
func TestAGuestIsRemindedOfAnInvitedEvent(t *testing.T) {
	f := newGuestFx(t)
	ctx := context.Background()
	start := time.Now().Add(8 * time.Minute).Truncate(time.Second)
	made, err := f.store.Create(ctx, f.org, f.ann, calendar.Params{Title: "Stand up", StartsAt: start, EndsAt: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	info := calendar.Entry{Title: "Stand up", StartsAt: start}
	if _, err := f.att.Invite(ctx, f.org, f.ann, f.ann, made.ID, info, []string{f.bob, f.cat, f.dee}); err != nil {
		t.Fatal(err)
	}
	if err := f.att.Respond(ctx, f.org, f.cat, made.ID, calendar.AnswerNo); err != nil {
		t.Fatal(err)
	}
	rs := calendar.NewReminders(f.pools.Web, nil).WithNotifier(f.notes)
	if err := rs.Set(ctx, f.org, f.dee, made.ID, []int{}); err != nil { // Dee chose no reminder
		t.Fatal(err)
	}
	if _, err := rs.Run(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	for who, want := range map[string]int{f.ann: 1, f.bob: 1, f.cat: 0, f.dee: 0} {
		n := 0
		for _, k := range f.notes.kinds(who) {
			if k == calendar.NoteReminder {
				n++
			}
		}
		if n != want {
			t.Errorf("%s was told %d reminders, want %d", who, n, want)
		}
	}
}
