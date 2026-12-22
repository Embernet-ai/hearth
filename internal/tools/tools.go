// Package tools is the Tools section: a launcher of cards to the other apps a company runs, set in the installation's
// configuration. Each card is a name, a line about what it is for, and the address of the live service.
package tools

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// Tool is one card.
type Tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Href        string `json:"href"`
	Icon        string `json:"icon"`
	// Category is the heading the card sits under on the Tools screen, written by whoever sets the installation up as a short line that says
	// what the group gets a person (for example "Run the plant floor"). Cards with the same category share one heading, in the order the
	// categories first appear. A card with none sits in the first group with no heading, so a list with no categories looks as it always did.
	Category string `json:"category,omitempty"`
	// Note is a short line under the card, for the one that signs in differently from the rest.
	Note string `json:"note,omitempty"`
}

// Parse reads the configured list. An empty value is no tools. A card with no name or an address that is not http or
// https is a mistake in the configuration and is refused, so it shows at startup and not as a dead card.
func Parse(raw string) ([]Tool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var out []Tool
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("tools: HEARTH_TOOLS is not a JSON list of cards: %w", err)
	}
	for i, t := range out {
		if strings.TrimSpace(t.Name) == "" {
			return nil, fmt.Errorf("tools: card %d has no name", i+1)
		}
		u, err := url.Parse(t.Href)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return nil, fmt.Errorf("tools: %q needs an http or https address, got %q", t.Name, t.Href)
		}
	}
	return out, nil
}

// PhoneName is the card's name: Rung is the phone product, in every place a person reads.
const PhoneName = "Rung"

// WithPhone puts the Rung card in the launcher. base is where the Rung web phone is (https://phone.example.com). An empty base
// leaves the cards as they are, and a card the installation already lists for that address is kept as written, so a company can
// word its own. The card goes at the end of the list, after the configured ones.
func WithPhone(cards []Tool, base string) ([]Tool, error) {
	base = strings.TrimSpace(base)
	if base == "" {
		return cards, nil
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("tools: HEARTH_PHONE_URL needs an http or https address, got %q", base)
	}
	href := strings.TrimRight(base, "/") + "/"
	for _, c := range cards {
		if strings.TrimRight(c.Href, "/") == strings.TrimRight(href, "/") {
			return cards, nil
		}
	}
	return append(cards, Tool{
		Name:        PhoneName,
		Description: "Calls, voicemail and your extension.",
		Href:        href,
		Icon:        "",
		Note:        "Signs in with Vord.",
		Category:    "Talk to your team and customers",
	}), nil
}

// PhoneBase is the address Rung's click to call is built on, or "" when no phone is set.
func PhoneBase(base string) string {
	return strings.TrimRight(strings.TrimSpace(base), "/")
}
