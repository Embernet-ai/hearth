package connect

// A message to somebody on the block list is refused before it reaches the provider: a new message, a reply, a reply to
// all, and a forward, whoever types the address and however it is spelled.

import (
	"context"
	"strings"
	"testing"

	"github.com/Embernet-ai/hearth/internal/blocklist"
)

type adminOnly string

func (a adminOnly) IsAdmin(_ context.Context, _, who string) (bool, error) {
	return who == string(a), nil
}

func TestMailToABlockedPersonOrCompanyIsRefusedAtEveryDoor(t *testing.T) {
	f := setup(t)
	f.turnOn(Mail)
	ctx := context.Background()
	bl := blocklist.New(f.db, adminOnly(f.dana))
	if _, err := bl.Add(ctx, f.org, f.dana, blocklist.Input{Kind: blocklist.Company, Name: "TS Controls", Domain: "ts-controls.com", Reason: "per Eric 2026-12-03"}); err != nil {
		t.Fatal(err)
	}
	if _, err := bl.Add(ctx, f.org, f.dana, blocklist.Input{Kind: blocklist.Person, Name: "Pat Direct", Email: "pat@gmail.com"}); err != nil {
		t.Fatal(err)
	}
	f.svc.blocks = bl
	f.fake.messages = []Message{
		{ID: "from-tom", Subject: "Quote", From: "Tom Sisk <Tom@TS-Controls.com>", To: []string{"dana@example.com"}, Body: "hello", Received: f.clock},
		{ID: "fine", Subject: "Hi", From: "fine@example.org", To: []string{"dana@example.com", "pat@gmail.com"}, Body: "hello", Received: f.clock},
	}
	wantBlocked := func(what string, err error, who string) {
		t.Helper()
		if !blocklist.IsBlocked(err) {
			t.Fatalf("%s: err = %v, want the block refusal", what, err)
		}
		for _, w := range []string{who, "block list", "Dana", "Nobody contacts them"} {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q is missing from %q", what, w, err.Error())
			}
		}
	}

	wantBlocked("send to a blocked domain", f.svc.SendMail(ctx, f.org, f.dana, Google, Outgoing{To: []string{"anyone@mail.ts-controls.com"}, Subject: "x", Body: "x"}), "anyone@mail.ts-controls.com")
	wantBlocked("a blocked person on Cc", f.svc.SendMail(ctx, f.org, f.dana, Google, Outgoing{To: []string{"fine@example.org"}, Cc: []string{"PAT@gmail.com"}, Subject: "x", Body: "x"}), "pat@gmail.com")
	wantBlocked("a blocked person on Bcc", f.svc.SendMail(ctx, f.org, f.dana, Google, Outgoing{To: []string{"fine@example.org"}, Bcc: []string{"Pat <pat@gmail.com>"}, Subject: "x", Body: "x"}), "pat@gmail.com")
	wantBlocked("a forward", f.svc.ForwardMail(ctx, f.org, f.dana, Google, "fine", Outgoing{To: []string{"tom@ts-controls.com"}, Body: "fyi"}), "tom@ts-controls.com")
	// A reply goes to whoever sent the message, whatever the form says.
	wantBlocked("a reply to a blocked sender", f.svc.ReplyMail(ctx, f.org, f.dana, Google, "from-tom", Outgoing{Body: "thanks"}, false), "tom@ts-controls.com")
	// A reply to all reaches everybody on the message.
	wantBlocked("a reply to all that includes a blocked person", f.svc.ReplyMail(ctx, f.org, f.dana, Google, "fine", Outgoing{Body: "thanks"}, true), "pat@gmail.com")

	if len(f.fake.sent) != 0 || len(f.fake.mailLog) != 0 {
		t.Fatalf("the provider was asked to send: sent %v log %v", f.fake.sent, f.fake.mailLog)
	}

	// Everybody else still gets mail, and a plain reply to a sender who is not blocked goes.
	if err := f.svc.SendMail(ctx, f.org, f.dana, Google, Outgoing{To: []string{"fine@example.org"}, Subject: "x", Body: "x"}); err != nil || len(f.fake.sent) != 1 {
		t.Fatalf("ordinary send: %v %v", err, f.fake.sent)
	}
	if err := f.svc.ReplyMail(ctx, f.org, f.dana, Google, "fine", Outgoing{Body: "thanks"}, false); err != nil {
		t.Fatalf("ordinary reply: %v", err)
	}

	// Taken off the list, the same send goes: the refusal is the list's doing.
	list, _ := bl.Active(ctx, f.org)
	for _, e := range list {
		if err := bl.Remove(ctx, f.org, f.dana, e.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.svc.SendMail(ctx, f.org, f.dana, Google, Outgoing{To: []string{"anyone@mail.ts-controls.com"}, Subject: "x", Body: "x"}); err != nil {
		t.Fatalf("after the entries came off: %v", err)
	}
}
