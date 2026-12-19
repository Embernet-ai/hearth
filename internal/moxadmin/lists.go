package moxadmin

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// List is a group address: mail to it goes to every member. Mox calls it an alias with members.
type List struct {
	Localpart string
	Domain    string
	Members   []string
	// PostPublic lets anybody write to the list, not only its members.
	PostPublic bool
}

// Address is localpart@domain.
func (l List) Address() string { return l.Localpart + "@" + l.Domain }

type aliasWire struct {
	Addresses    []string
	PostPublic   bool
	ListMembers  bool
	AllowMsgFrom bool
	LocalpartStr string
}

func split(addr string) (lp, dom string, err error) {
	addr = strings.ToLower(strings.TrimSpace(addr))
	i := strings.LastIndex(addr, "@")
	if i < 1 || i == len(addr)-1 {
		return "", "", fmt.Errorf("%q is not an address", addr)
	}
	return addr[:i], addr[i+1:], nil
}

// Lists is every group address on a domain.
func (c *Client) Lists(ctx context.Context, domain string) ([]List, error) {
	var raw []json.RawMessage
	if err := c.Call(ctx, "DomainLocalparts", &raw, domain); err != nil {
		return nil, err
	}
	if len(raw) < 2 {
		return nil, fmt.Errorf("the mail server answered an unexpected list")
	}
	var aliases map[string]aliasWire
	if err := json.Unmarshal(raw[1], &aliases); err != nil {
		return nil, err
	}
	var out []List
	for lp, a := range aliases {
		l := List{Localpart: lp, Domain: domain, Members: append([]string(nil), a.Addresses...), PostPublic: a.PostPublic}
		sort.Strings(l.Members)
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Localpart < out[j].Localpart })
	return out, nil
}

// AddList makes a group address with its members. Every member must be an address Mox delivers to or an outside address.
func (c *Client) AddList(ctx context.Context, address string, members []string, postPublic bool) error {
	lp, dom, err := split(address)
	if err != nil {
		return err
	}
	members = clean(members)
	if len(members) == 0 {
		return fmt.Errorf("a group address needs at least one member")
	}
	return c.Call(ctx, "AliasAdd", nil, lp, dom, aliasWire{Addresses: members, PostPublic: postPublic, ListMembers: false, AllowMsgFrom: false})
}

// SetMembers makes the list's members exactly this set: it adds the new and removes the gone.
func (c *Client) SetMembers(ctx context.Context, address string, want []string) error {
	lp, dom, err := split(address)
	if err != nil {
		return err
	}
	have, err := c.Lists(ctx, dom)
	if err != nil {
		return err
	}
	var cur []string
	for _, l := range have {
		if l.Localpart == lp {
			cur = l.Members
		}
	}
	want = clean(want)
	if len(want) == 0 {
		return fmt.Errorf("a group address needs at least one member")
	}
	add, remove := diff(want, cur), diff(cur, want)
	if len(add) > 0 {
		if err := c.Call(ctx, "AliasAddressesAdd", nil, lp, dom, add); err != nil {
			return err
		}
	}
	if len(remove) > 0 {
		return c.Call(ctx, "AliasAddressesRemove", nil, lp, dom, remove)
	}
	return nil
}

// RemoveList takes the group address away. Hearth keeps its own record of the members, so it can be put back.
func (c *Client) RemoveList(ctx context.Context, address string) error {
	lp, dom, err := split(address)
	if err != nil {
		return err
	}
	return c.Call(ctx, "AliasRemove", nil, lp, dom)
}

// AddAlias gives a mailbox another address that delivers to it (sales@ to somebody's mailbox).
func (c *Client) AddAlias(ctx context.Context, address, account string) error {
	if _, _, err := split(address); err != nil {
		return err
	}
	return c.Call(ctx, "AddressAdd", nil, strings.ToLower(strings.TrimSpace(address)), account)
}

// RemoveAlias takes an extra address off its mailbox.
func (c *Client) RemoveAlias(ctx context.Context, address string) error {
	return c.Call(ctx, "AddressRemove", nil, strings.ToLower(strings.TrimSpace(address)))
}

// Aliases are the extra addresses on a mailbox: every address of the account except its own login address.
func (c *Client) Aliases(ctx context.Context, account string) ([]string, error) {
	var raw []json.RawMessage
	if err := c.Call(ctx, "Account", &raw, account); err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var acc struct {
		Destinations map[string]json.RawMessage
	}
	if err := json.Unmarshal(raw[0], &acc); err != nil {
		return nil, err
	}
	var out []string
	for a := range acc.Destinations {
		out = append(out, a)
	}
	sort.Strings(out)
	return out, nil
}

// AddMailbox makes a mailbox with its first address and a password.
func (c *Client) AddMailbox(ctx context.Context, account, address, password string) error {
	if len(password) < 12 {
		return fmt.Errorf("a mailbox password is 12 characters or more")
	}
	if _, _, err := split(address); err != nil {
		return err
	}
	if err := c.Call(ctx, "AccountAdd", nil, account, strings.ToLower(strings.TrimSpace(address))); err != nil {
		return err
	}
	return c.Call(ctx, "SetPassword", nil, account, password)
}

// Records are the DNS records the domain needs: MX, SPF, DKIM, DMARC, MTA-STS and the client settings, one zone line each.
func (c *Client) Records(ctx context.Context, domain string) ([]string, error) {
	var out []string
	err := c.Call(ctx, "DomainRecords", &out, domain)
	return out, err
}

func clean(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range in {
		a = strings.ToLower(strings.TrimSpace(a))
		if a != "" && !seen[a] && strings.Contains(a, "@") {
			seen[a] = true
			out = append(out, a)
		}
	}
	sort.Strings(out)
	return out
}

func diff(a, b []string) []string {
	in := map[string]bool{}
	for _, x := range b {
		in[x] = true
	}
	var out []string
	for _, x := range a {
		if !in[x] {
			out = append(out, x)
		}
	}
	return out
}
