// Package mailtools is what sits on top of Hearth's mailbox: templates people write from, mail merge to a list, and group addresses
// kept on the Mox mail server app. A merge sends one message to each person from the sender's own address, with their name in it;
// nothing here sends from anywhere else.
package mailtools

import (
	"regexp"
	"sort"
	"strings"
)

// MaxMerge is the most people one merge sends to, the same ceiling Gmail's mail merge has.
const MaxMerge = 1500

// Fields are the placeholders a template may use, written {{name}}. Anything else in double braces is left as typed.
var Fields = []string{"name", "first_name", "email"}

var field = regexp.MustCompile(`\{\{\s*([a-z_]+)\s*\}\}`)

// Person is one recipient of a merge.
type Person struct{ Name, Email string }

// FirstName is the part of the name before the first space, or the name when there is none.
func (p Person) FirstName() string {
	n := strings.TrimSpace(p.Name)
	if i := strings.IndexAny(n, " \t"); i > 0 {
		return n[:i]
	}
	return n
}

func (p Person) value(f string) (string, bool) {
	switch f {
	case "name":
		if p.Name == "" {
			return p.Email, true
		}
		return p.Name, true
	case "first_name":
		if fn := p.FirstName(); fn != "" {
			return fn, true
		}
		return p.Email, true
	case "email":
		return p.Email, true
	}
	return "", false
}

// Render fills a template's placeholders for one person.
func Render(text string, p Person) string {
	return field.ReplaceAllStringFunc(text, func(m string) string {
		f := field.FindStringSubmatch(m)[1]
		if v, ok := p.value(f); ok {
			return v
		}
		return m
	})
}

// Unknown lists the placeholders in a template that are not fields, so the page can say so before anything is sent.
func Unknown(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range field.FindAllStringSubmatch(text, -1) {
		known := false
		for _, f := range Fields {
			if m[1] == f {
				known = true
			}
		}
		if !known && !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	sort.Strings(out)
	return out
}

// Parse reads recipients typed or pasted: one per line or separated by commas, as "Name <a@b>" or "a@b". Duplicates by address
// are dropped, and anything without an address is returned as bad.
func Parse(s string) (people []Person, bad []string) {
	seen := map[string]bool{}
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == ',' || r == ';' }) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, addr := "", part
		if i := strings.Index(part, "<"); i >= 0 && strings.HasSuffix(part, ">") {
			name, addr = strings.Trim(strings.TrimSpace(part[:i]), `"`), part[i+1:len(part)-1]
		}
		addr = strings.ToLower(strings.TrimSpace(addr))
		if i := strings.Index(addr, "@"); i < 1 || i == len(addr)-1 || strings.ContainsAny(addr, " \t<>") {
			bad = append(bad, part)
			continue
		}
		if !seen[addr] {
			seen[addr] = true
			people = append(people, Person{Name: name, Email: addr})
		}
	}
	return people, bad
}
