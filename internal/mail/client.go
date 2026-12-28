package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	gomail "github.com/emersion/go-message/mail"
)

// Server is where a person's mail lives.
type Server struct {
	IMAPHost, SMTPHost         string
	IMAPPort, SMTPPort         int
	IMAPSecurity, SMTPSecurity string
}

// Folder is one mailbox on the server.
type Folder struct {
	Name   string `json:"name"`
	Unseen int    `json:"unseen"`
	Total  int    `json:"total"`
}

// Summary is one line of a message list.
type Summary struct {
	UID     uint32    `json:"uid"`
	From    string    `json:"from"`
	Subject string    `json:"subject"`
	Date    time.Time `json:"date"`
	Seen    bool      `json:"seen"`
}

// Message is one message, read.
type Message struct {
	Summary
	To          []string `json:"to"`
	Cc          []string `json:"cc"`
	Text        string   `json:"text"`
	Attachments []string `json:"attachments"`
}

// Outgoing is a message to send.
type Outgoing struct {
	To, Cc  []string
	Subject string
	Body    string
	// Attachments are files sent with the message.
	Attachments []Attachment
	// ReplyTo is where a reply goes, when it is not the sender (a forwarded message replies to its first sender).
	ReplyTo string
	// Headers are extra header fields, one value each.
	Headers map[string]string
}

// Attachment is one file sent with a message.
type Attachment struct {
	Name, ContentType string
	Data              []byte
}

// maxAttachments is the most a message may carry in all: what mail servers commonly accept.
const maxAttachments = 20 << 20

const dialTimeout = 15 * time.Second

func (s Server) imapDial() (*imapclient.Client, error) {
	addr := net.JoinHostPort(s.IMAPHost, strconv.Itoa(s.IMAPPort))
	opts := &imapclient.Options{Dialer: &net.Dialer{Timeout: dialTimeout}, TLSConfig: &tls.Config{ServerName: s.IMAPHost, MinVersion: tls.VersionTLS12}}
	switch s.IMAPSecurity {
	case "tls":
		return imapclient.DialTLS(addr, opts)
	case "starttls":
		return imapclient.DialStartTLS(addr, opts)
	case "none":
		return imapclient.DialInsecure(addr, opts)
	}
	return nil, fmt.Errorf("mail: unknown IMAP security %q", s.IMAPSecurity)
}

// session logs in, runs f, and always logs out.
func (s Server) session(user, pass string, f func(c *imapclient.Client) error) error {
	c, err := s.imapDial()
	if err != nil {
		return fmt.Errorf("mail: cannot reach the mail server: %w", err)
	}
	defer c.Close()
	if err := c.Login(user, pass).Wait(); err != nil {
		return ErrLogin
	}
	defer func() { _ = c.Logout().Wait() }()
	return f(c)
}

// ErrLogin is a refused sign-in to the mail server.
var ErrLogin = errors.New("the mail server refused that address and password")

// Check signs in and lists nothing: it says whether the mailbox is reachable.
func (s Server) Check(user, pass string) error {
	return s.session(user, pass, func(c *imapclient.Client) error { return nil })
}

// Folders lists every folder with its counts.
func (s Server) Folders(user, pass string) ([]Folder, error) {
	var out []Folder
	err := s.session(user, pass, func(c *imapclient.Client) error {
		list, err := c.List("", "*", &imap.ListOptions{ReturnStatus: &imap.StatusOptions{NumMessages: true, NumUnseen: true}}).Collect()
		if err != nil {
			return err
		}
		for _, m := range list {
			f := Folder{Name: m.Mailbox}
			if strings.EqualFold(f.Name, "INBOX") {
				f.Name = "Inbox" // IMAP spells it INBOX and treats it without regard to case; people read Inbox
			}
			if m.Status != nil {
				if m.Status.NumMessages != nil {
					f.Total = int(*m.Status.NumMessages)
				}
				if m.Status.NumUnseen != nil {
					f.Unseen = int(*m.Status.NumUnseen)
				}
			}
			out = append(out, f)
		}
		return nil
	})
	return out, err
}

func addrText(a []imap.Address) string {
	if len(a) == 0 {
		return ""
	}
	x := a[0]
	if x.Name != "" {
		return x.Name + " <" + x.Addr() + ">"
	}
	return x.Addr()
}

// List returns one page of a folder, newest first.
func (s Server) List(user, pass, folder string, offset, limit int) ([]Summary, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var out []Summary
	total := 0
	err := s.session(user, pass, func(c *imapclient.Client) error {
		sel, err := c.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait()
		if err != nil {
			return ErrNoFolder
		}
		total = int(sel.NumMessages)
		hi := total - offset
		if hi < 1 {
			return nil
		}
		lo := hi - limit + 1
		if lo < 1 {
			lo = 1
		}
		var set imap.SeqSet
		set.AddRange(uint32(lo), uint32(hi))
		msgs, err := c.Fetch(set, &imap.FetchOptions{UID: true, Flags: true, Envelope: true}).Collect()
		if err != nil {
			return err
		}
		for i := len(msgs) - 1; i >= 0; i-- {
			m := msgs[i]
			sm := Summary{UID: uint32(m.UID)}
			if m.Envelope != nil {
				sm.From, sm.Subject, sm.Date = addrText(m.Envelope.From), m.Envelope.Subject, m.Envelope.Date
			}
			for _, f := range m.Flags {
				if f == imap.FlagSeen {
					sm.Seen = true
				}
			}
			out = append(out, sm)
		}
		return nil
	})
	return out, total, err
}

// ErrNoFolder is a folder the server does not have.
var ErrNoFolder = errors.New("that folder does not exist")

// ErrNoMessage is a message the folder does not hold.
var ErrNoMessage = errors.New("that message is not in the folder")

func parse(raw []byte) (Message, error) {
	var m Message
	r, err := gomail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return m, err
	}
	h := r.Header
	m.Subject, _ = h.Subject()
	m.Date, _ = h.Date()
	list := func(k string) []string {
		a, _ := h.AddressList(k)
		var out []string
		for _, x := range a {
			out = append(out, x.String())
		}
		return out
	}
	if f := list("From"); len(f) > 0 {
		m.From = f[0]
	}
	m.To, m.Cc = list("To"), list("Cc")
	var html string
	for {
		p, err := r.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			break
		}
		switch ph := p.Header.(type) {
		case *gomail.InlineHeader:
			ct, _, _ := ph.ContentType()
			b, _ := io.ReadAll(io.LimitReader(p.Body, 4<<20))
			if ct == "text/plain" && m.Text == "" {
				m.Text = string(b)
			} else if ct == "text/html" && html == "" {
				html = string(b)
			}
		case *gomail.AttachmentHeader:
			if n, _ := ph.Filename(); n != "" {
				m.Attachments = append(m.Attachments, n)
			}
		}
	}
	if m.Text == "" && html != "" {
		m.Text = strings.TrimSpace(stripTags(html))
	}
	return m, nil
}

func stripTags(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
			b.WriteByte(' ')
		case !in:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Read fetches one message by UID and marks it seen.
func (s Server) Read(user, pass, folder string, uid uint32) (Message, error) {
	return s.read(user, pass, folder, uid, false)
}

// Peek reads one message without marking it seen, for a reader that is not the person opening it (the Notebook looks things up for them).
func (s Server) Peek(user, pass, folder string, uid uint32) (Message, error) {
	return s.read(user, pass, folder, uid, true)
}

func (s Server) read(user, pass, folder string, uid uint32, peek bool) (Message, error) {
	var out Message
	err := s.session(user, pass, func(c *imapclient.Client) error {
		if _, err := c.Select(folder, nil).Wait(); err != nil {
			return ErrNoFolder
		}
		set := imap.UIDSetNum(imap.UID(uid))
		sec := &imap.FetchItemBodySection{Peek: peek}
		msgs, err := c.Fetch(set, &imap.FetchOptions{UID: true, Flags: true, BodySection: []*imap.FetchItemBodySection{sec}}).Collect()
		if err != nil {
			return err
		}
		if len(msgs) == 0 {
			return ErrNoMessage
		}
		raw := msgs[0].FindBodySection(sec)
		m, err := parse(raw)
		if err != nil {
			return err
		}
		m.UID = uid
		m.Seen = true
		if peek {
			m.Seen = false
			for _, f := range msgs[0].Flags {
				if f == imap.FlagSeen {
					m.Seen = true
				}
			}
		}
		out = m
		return nil
	})
	return out, err
}

// Archive moves a message to the Archive folder, making it first. A delete in Hearth archives, and this is the same.
func (s Server) Archive(user, pass, folder string, uid uint32) error {
	return s.session(user, pass, func(c *imapclient.Client) error {
		if _, err := c.Select(folder, nil).Wait(); err != nil {
			return ErrNoFolder
		}
		if err := c.Create("Archive", nil).Wait(); err != nil {
			// already there is fine; a real failure shows on the move
			_ = err
		}
		if _, err := c.Move(imap.UIDSetNum(imap.UID(uid)), "Archive").Wait(); err != nil {
			return ErrNoMessage
		}
		return nil
	})
}

// Send submits a message as the person.
func (s Server) Send(user, pass string, o Outgoing) error {
	raw, from, rcpt, err := compose(user, o)
	if err != nil {
		return err
	}
	return s.submit(user, pass, from, rcpt, raw)
}

// compose writes the message: its bytes, the envelope sender and the recipients.
func compose(user string, o Outgoing) ([]byte, string, []string, error) {
	to := append(append([]string{}, o.To...), o.Cc...)
	if len(o.To) == 0 {
		return nil, "", nil, errors.New("mail: say who it is to")
	}
	var buf bytes.Buffer
	var h gomail.Header
	h.SetDate(time.Now())
	h.SetSubject(o.Subject)
	from, err := gomail.ParseAddress(user)
	if err != nil {
		return nil, "", nil, fmt.Errorf("mail: %q is not an address", user)
	}
	h.SetAddressList("From", []*gomail.Address{from})
	if o.ReplyTo != "" {
		rt, err := gomail.ParseAddress(o.ReplyTo)
		if err != nil {
			return nil, "", nil, fmt.Errorf("mail: %q is not an address", o.ReplyTo)
		}
		h.SetAddressList("Reply-To", []*gomail.Address{rt})
	}
	for k, v := range o.Headers {
		h.Set(k, v)
	}
	var tos, ccs []*gomail.Address
	for _, a := range o.To {
		x, err := gomail.ParseAddress(a)
		if err != nil {
			return nil, "", nil, fmt.Errorf("mail: %q is not an address", a)
		}
		tos = append(tos, x)
	}
	for _, a := range o.Cc {
		x, err := gomail.ParseAddress(a)
		if err != nil {
			return nil, "", nil, fmt.Errorf("mail: %q is not an address", a)
		}
		ccs = append(ccs, x)
	}
	h.SetAddressList("To", tos)
	if len(ccs) > 0 {
		h.SetAddressList("Cc", ccs)
	}
	var total int
	for _, a := range o.Attachments {
		total += len(a.Data)
	}
	if total > maxAttachments {
		return nil, "", nil, errors.New("mail: the attachments are over 20 MB together")
	}
	if len(o.Attachments) == 0 {
		w, err := gomail.CreateSingleInlineWriter(&buf, h)
		if err != nil {
			return nil, "", nil, err
		}
		if _, err := io.WriteString(w, o.Body); err != nil {
			return nil, "", nil, err
		}
		if err := w.Close(); err != nil {
			return nil, "", nil, err
		}
		return buf.Bytes(), from.Address, addrOnly(to), nil
	}
	mw, err := gomail.CreateWriter(&buf, h)
	if err != nil {
		return nil, "", nil, err
	}
	tw, err := mw.CreateInline()
	if err != nil {
		return nil, "", nil, err
	}
	var th gomail.InlineHeader
	th.Set("Content-Type", "text/plain; charset=utf-8")
	pw, err := tw.CreatePart(th)
	if err != nil {
		return nil, "", nil, err
	}
	if _, err := io.WriteString(pw, o.Body); err != nil {
		return nil, "", nil, err
	}
	if err := pw.Close(); err != nil {
		return nil, "", nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, "", nil, err
	}
	for _, a := range o.Attachments {
		var ah gomail.AttachmentHeader
		ct := a.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		ah.Set("Content-Type", ct)
		ah.SetFilename(a.Name)
		aw, err := mw.CreateAttachment(ah)
		if err != nil {
			return nil, "", nil, err
		}
		if _, err := aw.Write(a.Data); err != nil {
			return nil, "", nil, err
		}
		if err := aw.Close(); err != nil {
			return nil, "", nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, "", nil, err
	}
	return buf.Bytes(), from.Address, addrOnly(to), nil
}

func addrOnly(in []string) []string {
	var out []string
	for _, a := range in {
		if x, err := gomail.ParseAddress(a); err == nil {
			out = append(out, x.Address)
		}
	}
	return out
}

func (s Server) submit(user, pass, from string, to []string, msg []byte) error {
	addr := net.JoinHostPort(s.SMTPHost, strconv.Itoa(s.SMTPPort))
	d := &net.Dialer{Timeout: dialTimeout}
	cfg := &tls.Config{ServerName: s.SMTPHost, MinVersion: tls.VersionTLS12}
	var c *smtp.Client
	var err error
	switch s.SMTPSecurity {
	case "tls":
		conn, derr := tls.DialWithDialer(d, "tcp", addr, cfg)
		if derr != nil {
			return fmt.Errorf("mail: cannot reach the mail server: %w", derr)
		}
		c, err = smtp.NewClient(conn, s.SMTPHost)
	default:
		conn, derr := d.DialContext(context.Background(), "tcp", addr)
		if derr != nil {
			return fmt.Errorf("mail: cannot reach the mail server: %w", derr)
		}
		c, err = smtp.NewClient(conn, s.SMTPHost)
		if err == nil && s.SMTPSecurity == "starttls" {
			err = c.StartTLS(cfg)
		}
	}
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.Auth(plainAuth{user: user, pass: pass}); err != nil {
		return ErrLogin
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	for _, a := range to {
		if err := c.Rcpt(a); err != nil {
			return fmt.Errorf("mail: the server refused %s: %w", a, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// plainAuth is PLAIN without the standard library's refusal to send over a link the client did not encrypt: the choice
// to use no encryption is the administrator's, made in the settings and on a link they own.
type plainAuth struct{ user, pass string }

func (a plainAuth) Start(*smtp.ServerInfo) (string, []byte, error) {
	return "PLAIN", []byte("\x00" + a.user + "\x00" + a.pass), nil
}
func (a plainAuth) Next([]byte, bool) ([]byte, error) { return nil, nil }

// Append files a raw message in a folder, making the folder first. It is how an import puts mail in a mailbox.
func (s Server) Append(user, pass, folder string, raw []byte, when time.Time, seen bool) error {
	if len(raw) == 0 {
		return errors.New("mail: there is no message to file")
	}
	return s.session(user, pass, func(c *imapclient.Client) error {
		_ = c.Create(folder, nil).Wait() // already there is fine
		o := &imap.AppendOptions{Time: when}
		if seen {
			o.Flags = []imap.Flag{imap.FlagSeen}
		}
		ap := c.Append(folder, int64(len(raw)), o)
		if _, err := ap.Write(raw); err != nil {
			return err
		}
		if err := ap.Close(); err != nil {
			return err
		}
		_, err := ap.Wait()
		return err
	})
}

// Search finds messages in a folder whose header or body holds the text, within an optional date range, newest first.
func (s Server) Search(user, pass, folder, text string, from, to time.Time, limit int) ([]Summary, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var out []Summary
	err := s.session(user, pass, func(c *imapclient.Client) error {
		if _, err := c.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
			return ErrNoFolder
		}
		crit := &imap.SearchCriteria{Since: from, Before: to}
		if text != "" {
			crit.Text = []string{text}
		}
		res, err := c.UIDSearch(crit, nil).Wait()
		if err != nil {
			return err
		}
		uids := res.AllUIDs()
		if len(uids) == 0 {
			return nil
		}
		if len(uids) > limit {
			uids = uids[len(uids)-limit:]
		}
		msgs, err := c.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{UID: true, Flags: true, Envelope: true}).Collect()
		if err != nil {
			return err
		}
		for i := len(msgs) - 1; i >= 0; i-- {
			m := msgs[i]
			sm := Summary{UID: uint32(m.UID)}
			if m.Envelope != nil {
				sm.From, sm.Subject, sm.Date = addrText(m.Envelope.From), m.Envelope.Subject, m.Envelope.Date
			}
			for _, f := range m.Flags {
				if f == imap.FlagSeen {
					sm.Seen = true
				}
			}
			out = append(out, sm)
		}
		return nil
	})
	return out, err
}
