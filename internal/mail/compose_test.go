package mail

import (
	"bytes"
	"io"
	"testing"

	gomail "github.com/emersion/go-message/mail"
)

func TestComposeWithAttachment(t *testing.T) {
	raw, from, rcpt, err := compose("ann@example.com", Outgoing{To: []string{"bob@example.com"}, Subject: "Plan", Body: "see attached", Attachments: []Attachment{{Name: "plan.txt", ContentType: "text/plain", Data: []byte("hello file")}}})
	if err != nil || from != "ann@example.com" || len(rcpt) != 1 {
		t.Fatalf("compose: %v %q %v", err, from, rcpt)
	}
	r, err := gomail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var body, file string
	for {
		p, err := r.NextPart()
		if err != nil {
			break
		}
		b, _ := io.ReadAll(p.Body)
		switch h := p.Header.(type) {
		case *gomail.InlineHeader:
			body = string(b)
		case *gomail.AttachmentHeader:
			n, _ := h.Filename()
			file = n + ":" + string(b)
		}
	}
	if body != "see attached" || file != "plan.txt:hello file" {
		t.Fatalf("body=%q file=%q", body, file)
	}
	if _, _, _, err := compose("ann@example.com", Outgoing{To: []string{"bob@example.com"}, Attachments: []Attachment{{Name: "big", Data: make([]byte, maxAttachments+1)}}}); err == nil {
		t.Fatal("over-size attachments must be refused")
	}
}

func TestComposePlain(t *testing.T) {
	raw, _, _, err := compose("ann@example.com", Outgoing{To: []string{"bob@example.com"}, Subject: "Hi", Body: "text"})
	if err != nil || !bytes.Contains(raw, []byte("text")) {
		t.Fatalf("%v %s", err, raw)
	}
}
