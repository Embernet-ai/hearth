package mail

import (
	"errors"
	"strings"
	"testing"
)

const sample = "From: Ana Pérez <ana@example.org>\r\nTo: info@hotloop.io\r\nDate: Mon, 28 Dec 2026 09:00:00 +0000\r\nSubject: Pricing for six plants\r\nMessage-ID: <a1@example.org>\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nHello, we run six plants.\r\n"

func TestForwardOutgoingKeepsTheSenderAndTheOriginal(t *testing.T) {
	o, err := forwardOutgoing("info@hotloop.io", []byte(sample), []string{"helpdesk@fireballz.ai"})
	if err != nil {
		t.Fatal(err)
	}
	if o.Subject != "Fwd: Pricing for six plants" {
		t.Fatalf("subject %q", o.Subject)
	}
	if !strings.Contains(o.ReplyTo, "ana@example.org") {
		t.Fatalf("reply-to %q", o.ReplyTo)
	}
	if !strings.Contains(o.Body, "Hello, we run six plants.") || !strings.Contains(o.Body, "Ana") {
		t.Fatalf("body %q", o.Body)
	}
	if len(o.Attachments) != 1 || o.Attachments[0].ContentType != "message/rfc822" || string(o.Attachments[0].Data) != sample {
		t.Fatal("the original message is not attached whole")
	}
	raw, from, rcpt, err := compose("info@hotloop.io", o)
	if err != nil {
		t.Fatal(err)
	}
	if from != "info@hotloop.io" || len(rcpt) != 1 || rcpt[0] != "helpdesk@fireballz.ai" {
		t.Fatalf("envelope %q %v", from, rcpt)
	}
	for _, want := range []string{"Reply-To:", "X-Hearth-Forwarded: info@hotloop.io", "message/rfc822", "Fwd: Pricing for six plants"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("the forwarded message lacks %q", want)
		}
	}
}

func TestAMessageForwardedByThisAddressIsALoop(t *testing.T) {
	again := "X-Hearth-Forwarded: info@hotloop.io\r\n" + sample
	if _, err := forwardOutgoing("info@hotloop.io", []byte(again), []string{"helpdesk@fireballz.ai"}); !errors.Is(err, ErrLoop) {
		t.Fatalf("want ErrLoop, got %v", err)
	}
	// another address's mark is not a loop for this one
	other := "X-Hearth-Forwarded: sales@hotloop.io\r\n" + sample
	if _, err := forwardOutgoing("info@hotloop.io", []byte(other), []string{"helpdesk@fireballz.ai"}); err != nil {
		t.Fatal(err)
	}
	// the text in a body that mentions the header is not the header
	body := sample + "X-Hearth-Forwarded: info@hotloop.io\r\n"
	if _, err := forwardOutgoing("info@hotloop.io", []byte(body), []string{"helpdesk@fireballz.ai"}); err != nil {
		t.Fatal(err)
	}
}

func TestForwardNeedsAnAddress(t *testing.T) {
	if _, err := forwardOutgoing("info@hotloop.io", []byte(sample), nil); err == nil {
		t.Fatal("a forward with nobody to send to was built")
	}
}
