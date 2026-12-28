package mailforward

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	hmail "github.com/Embernet-ai/hearth/internal/mail"
)

type fakeMail struct {
	inbox    []hmail.Summary
	forwards []string
	archived []uint32
	fail     map[uint32]error
}

func (f *fakeMail) List(user, pass, folder string, offset, limit int) ([]hmail.Summary, int, error) {
	// newest first, like the real server
	out := make([]hmail.Summary, 0, len(f.inbox))
	for i := len(f.inbox) - 1; i >= 0; i-- {
		out = append(out, f.inbox[i])
	}
	return out, len(out), nil
}
func (f *fakeMail) Forward(user, pass, folder string, uid uint32, to []string) error {
	if err := f.fail[uid]; err != nil {
		return err
	}
	f.forwards = append(f.forwards, fmt.Sprintf("%d>%s", uid, strings.Join(to, ",")))
	f.remove(uid)
	return nil
}
func (f *fakeMail) Archive(user, pass, folder string, uid uint32) error {
	f.archived = append(f.archived, uid)
	f.remove(uid)
	return nil
}
func (f *fakeMail) remove(uid uint32) {
	for i, m := range f.inbox {
		if m.UID == uid {
			f.inbox = append(f.inbox[:i], f.inbox[i+1:]...)
			return
		}
	}
}

type fakeAdmin struct {
	exists  bool
	created []string
}

func (a *fakeAdmin) Aliases(ctx context.Context, account string) ([]string, error) {
	if a.exists {
		return nil, nil
	}
	return nil, errors.New("no such account")
}
func (a *fakeAdmin) AddMailbox(ctx context.Context, account, address, password string) error {
	if len(password) < 12 {
		return errors.New("short password")
	}
	a.created = append(a.created, account+" "+address)
	a.exists = true
	return nil
}

func newF(m *fakeMail, a *fakeAdmin) *Forwarder {
	return &Forwarder{Rules: []Rule{{Address: "info@hotloop.io", To: []string{"helpdesk@fireballz.ai"}}}, Mail: m, Admin: a, Secret: "admin-secret"}
}

func TestForwardsOldestFirstAndMakesTheMailboxOnce(t *testing.T) {
	m := &fakeMail{inbox: []hmail.Summary{{UID: 3}, {UID: 1}, {UID: 2}}}
	a := &fakeAdmin{}
	f := newF(m, a)
	f.Once(context.Background())
	f.Once(context.Background())
	if got := strings.Join(m.forwards, " "); got != "1>helpdesk@fireballz.ai 2>helpdesk@fireballz.ai 3>helpdesk@fireballz.ai" {
		t.Fatalf("forwarded %q", got)
	}
	if len(a.created) != 1 || a.created[0] != "fwd-info-at-hotloop-io info@hotloop.io" {
		t.Fatalf("mailboxes made %v", a.created)
	}
}

func TestAMessageThatFailsStaysUntilItGoesThenIsLeftForAPerson(t *testing.T) {
	m := &fakeMail{inbox: []hmail.Summary{{UID: 1}, {UID: 2}}, fail: map[uint32]error{1: errors.New("refused")}}
	f := newF(m, &fakeAdmin{exists: true})
	for i := 0; i < maxAttempts+3; i++ {
		f.Once(context.Background())
	}
	if len(m.inbox) != 1 || m.inbox[0].UID != 1 {
		t.Fatalf("the failing message must stay and the other must go: %v", m.inbox)
	}
	if len(m.forwards) != 1 {
		t.Fatalf("forwards %v", m.forwards)
	}
	// it is not tried again once it is left for a person
	delete(m.fail, 1)
	f.Once(context.Background())
	if len(m.inbox) != 1 {
		t.Fatal("a message given up on was tried again")
	}
}

func TestALoopIsArchivedNotSent(t *testing.T) {
	m := &fakeMail{inbox: []hmail.Summary{{UID: 7}}, fail: map[uint32]error{7: hmail.ErrLoop}}
	f := newF(m, &fakeAdmin{exists: true})
	f.Once(context.Background())
	if len(m.forwards) != 0 || len(m.archived) != 1 || m.archived[0] != 7 {
		t.Fatalf("forwards %v archived %v", m.forwards, m.archived)
	}
}

func TestPasswordIsStableAndLongEnough(t *testing.T) {
	p := Password("s", "Info@Hotloop.io")
	if p != Password("s", "info@hotloop.io") || len(p) != 40 || p == Password("t", "info@hotloop.io") {
		t.Fatalf("password %q", p)
	}
}

func TestValidate(t *testing.T) {
	ok := []Rule{{Address: "info@hotloop.io", To: []string{"helpdesk@fireballz.ai"}}}
	if err := Validate(ok); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string][]Rule{
		"no address": {{Address: "info", To: []string{"a@b.c"}}},
		"no target":  {{Address: "a@b.c"}},
		"itself":     {{Address: "a@b.c", To: []string{"A@b.c"}}},
		"twice":      {{Address: "a@b.c", To: []string{"x@y.z"}}, {Address: "A@b.c", To: []string{"x@y.z"}}},
	} {
		if Validate(bad) == nil {
			t.Fatalf("%s was accepted", name)
		}
	}
}
