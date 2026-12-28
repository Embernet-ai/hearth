// Package mailforward resends the mail that arrives at an address to other addresses, for an address that should land in someone else's inbox:
// info@hotloop.io into the helpdesk, a public contact into the team that answers it.
//
// The mail server app (Mox) keeps every address on its own mailboxes and cannot send a copy outside yet, so Hearth does the resending. Each rule names
// an address and where it goes. For every rule Hearth keeps one mailbox on the company mail server (made here when it is missing, with a password only
// Hearth can work out from the admin password), reads its inbox every half minute, resends each message to the targets and moves it to Archive, so the
// mailbox keeps a copy of everything it forwarded. A message that fails is tried again on the next pass; after five failures it stays in the inbox,
// is logged, and is left for a person. Nothing is dropped and nothing is sent twice: a message leaves the inbox only after the server accepted its copy.
package mailforward

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	hmail "github.com/Embernet-ai/hearth/internal/mail"
)

// Rule sends what arrives at Address to every address in To.
type Rule struct {
	Address string   `json:"address"`
	To      []string `json:"to"`
}

// Mailbox is the company mail server as the forwarder uses it.
type Mailbox interface {
	List(user, pass, folder string, offset, limit int) ([]hmail.Summary, int, error)
	Forward(user, pass, folder string, uid uint32, to []string) error
	Archive(user, pass, folder string, uid uint32) error
}

// Admin is the mail server's admin API as the forwarder uses it.
type Admin interface {
	Aliases(ctx context.Context, account string) ([]string, error)
	AddMailbox(ctx context.Context, account, address, password string) error
}

// maxAttempts is how many passes try one message before it is left for a person.
const maxAttempts = 5

// pageSize is how many inbox messages one pass reads for one rule; a larger backlog drains over the next passes.
const pageSize = 100

// Forwarder runs the rules.
type Forwarder struct {
	Rules    []Rule
	Mail     Mailbox
	Admin    Admin
	Secret   string // the admin password: the mailbox passwords are worked out from it
	Interval time.Duration
	Log      *slog.Logger
	// Exclusive takes the right to run a pass, so two replicas never forward the same message. It returns a release and whether the pass is ours.
	// Nil means this is the only copy running.
	Exclusive func(ctx context.Context) (release func(), ok bool)

	mu       sync.Mutex
	made     map[string]bool
	attempts map[string]int
}

// Validate says what is wrong with the rules, or nothing.
func Validate(rules []Rule) error {
	seen := map[string]bool{}
	for _, r := range rules {
		a := strings.ToLower(strings.TrimSpace(r.Address))
		if !strings.Contains(a, "@") || strings.ContainsAny(a, " <>,;") {
			return fmt.Errorf("mailforward: %q is not an address", r.Address)
		}
		if seen[a] {
			return fmt.Errorf("mailforward: %s is listed twice", a)
		}
		seen[a] = true
		if len(r.To) == 0 {
			return fmt.Errorf("mailforward: %s has nobody to forward to", a)
		}
		for _, t := range r.To {
			t = strings.ToLower(strings.TrimSpace(t))
			if !strings.Contains(t, "@") || strings.ContainsAny(t, " <>,;") {
				return fmt.Errorf("mailforward: %q is not an address", t)
			}
			if t == a {
				return fmt.Errorf("mailforward: %s forwards to itself", a)
			}
		}
	}
	return nil
}

// Account is the mail server account that holds an address's mail: fwd-info-at-hotloop-io for info@hotloop.io.
func Account(address string) string {
	a := strings.ToLower(strings.TrimSpace(address))
	return "fwd-" + strings.NewReplacer("@", "-at-", ".", "-", "_", "-", "+", "-").Replace(a)
}

// Password is the mailbox password for an address: the same on every pass and every pod, and unknown to anyone without the admin password.
func Password(secret, address string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("mailforward:" + strings.ToLower(strings.TrimSpace(address))))
	return hex.EncodeToString(m.Sum(nil))[:40]
}

func (f *Forwarder) log() *slog.Logger {
	if f.Log != nil {
		return f.Log
	}
	return slog.Default()
}

// Run passes over the rules until ctx ends.
func (f *Forwarder) Run(ctx context.Context) {
	iv := f.Interval
	if iv <= 0 {
		iv = 30 * time.Second
	}
	t := time.NewTicker(iv)
	defer t.Stop()
	for {
		f.Once(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Once makes one pass over every rule.
func (f *Forwarder) Once(ctx context.Context) {
	if f.Exclusive != nil {
		release, ok := f.Exclusive(ctx)
		if !ok {
			return
		}
		defer release()
	}
	for _, r := range f.Rules {
		if ctx.Err() != nil {
			return
		}
		if err := f.rule(ctx, r); err != nil {
			f.log().Error("mailforward", "address", r.Address, "error", err.Error())
		}
	}
}

func (f *Forwarder) ensure(ctx context.Context, r Rule) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.made == nil {
		f.made = map[string]bool{}
	}
	if f.made[r.Address] {
		return nil
	}
	acct := Account(r.Address)
	if _, err := f.Admin.Aliases(ctx, acct); err != nil {
		if err := f.Admin.AddMailbox(ctx, acct, strings.ToLower(strings.TrimSpace(r.Address)), Password(f.Secret, r.Address)); err != nil {
			return fmt.Errorf("making the mailbox: %w", err)
		}
		f.log().Info("mailforward: made the mailbox", "address", r.Address, "account", acct)
	}
	f.made[r.Address] = true
	return nil
}

func (f *Forwarder) rule(ctx context.Context, r Rule) error {
	if err := f.ensure(ctx, r); err != nil {
		return err
	}
	user, pass := strings.ToLower(strings.TrimSpace(r.Address)), Password(f.Secret, r.Address)
	list, _, err := f.Mail.List(user, pass, "INBOX", 0, pageSize)
	if err != nil {
		return fmt.Errorf("reading the inbox: %w", err)
	}
	// List is newest first; the oldest goes first so the helpdesk reads them in the order they came.
	sort.SliceStable(list, func(i, j int) bool { return list[i].UID < list[j].UID })
	var errs []string
	for _, m := range list {
		key := fmt.Sprintf("%s/%d", user, m.UID)
		f.mu.Lock()
		if f.attempts == nil {
			f.attempts = map[string]int{}
		}
		n := f.attempts[key]
		f.mu.Unlock()
		if n >= maxAttempts {
			continue
		}
		err := f.Mail.Forward(user, pass, "INBOX", m.UID, r.To)
		if errors.Is(err, hmail.ErrLoop) {
			// Already forwarded once by this address: keep it, do not send it round again.
			err = f.Mail.Archive(user, pass, "INBOX", m.UID)
		}
		if err == nil {
			f.mu.Lock()
			delete(f.attempts, key)
			f.mu.Unlock()
			continue
		}
		f.mu.Lock()
		f.attempts[key] = n + 1
		f.mu.Unlock()
		if n+1 >= maxAttempts {
			f.log().Error("mailforward: left in the inbox for a person", "address", r.Address, "uid", m.UID, "subject", m.Subject, "error", err.Error())
		}
		errs = append(errs, fmt.Sprintf("uid %d: %v", m.UID, err))
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}
