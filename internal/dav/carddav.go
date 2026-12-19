package dav

import (
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/emersion/go-vcard"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/carddav"

	"github.com/Embernet-ai/hearth/internal/crm"
)

type cardBackend struct{ s *Server }

func cardHome() string      { return CardPrefix + "/me/addressbooks/" }
func cardPrincipal() string { return CardPrefix + "/me/" }
func bookPath() string      { return cardHome() + "contacts/" }

func parseCardPath(p string) (name string, ok bool) {
	p = strings.TrimPrefix(path.Clean(p), CardPrefix)
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) < 3 || parts[0] != "me" || parts[1] != "addressbooks" || parts[2] != "contacts" || len(parts) > 4 {
		return "", false
	}
	if len(parts) == 4 {
		name = parts[3]
	}
	return name, true
}

func (b *cardBackend) CurrentUserPrincipal(ctx context.Context) (string, error) {
	return cardPrincipal(), nil
}
func (b *cardBackend) AddressBookHomeSetPath(ctx context.Context) (string, error) {
	return cardHome(), nil
}

func (b *cardBackend) book() carddav.AddressBook {
	return carddav.AddressBook{Path: bookPath(), Name: "Hearth contacts", Description: "The people and companies you can see in Hearth",
		MaxResourceSize:      1 << 20,
		SupportedAddressData: []carddav.AddressDataType{{ContentType: "text/vcard", Version: "3.0"}, {ContentType: "text/vcard", Version: "4.0"}}}
}

func (b *cardBackend) ListAddressBooks(ctx context.Context) ([]carddav.AddressBook, error) {
	return []carddav.AddressBook{b.book()}, nil
}

func (b *cardBackend) GetAddressBook(ctx context.Context, p string) (*carddav.AddressBook, error) {
	if name, ok := parseCardPath(p); !ok || name != "" {
		return nil, webdav.NewHTTPError(http.StatusNotFound, errors.New("no such address book"))
	}
	ab := b.book()
	return &ab, nil
}

func (b *cardBackend) CreateAddressBook(ctx context.Context, ab *carddav.AddressBook) error {
	return webdav.NewHTTPError(http.StatusForbidden, errors.New("your contacts are one address book"))
}

func (b *cardBackend) DeleteAddressBook(ctx context.Context, p string) error {
	return webdav.NewHTTPError(http.StatusForbidden, errors.New("the address book cannot be removed"))
}

func (b *cardBackend) names(ctx context.Context) (byName map[string]string, byID map[string]resource, err error) {
	return (&calBackend{s: b.s}).names(ctx, "contact")
}

func (b *cardBackend) contacts(ctx context.Context) ([]*crm.Contact, error) {
	w := whoFrom(ctx)
	return b.s.crm.Contacts(ctx, w.org, w.subjects, "", "")
}

func (b *cardBackend) objects(ctx context.Context) ([]carddav.AddressObject, error) {
	cs, err := b.contacts(ctx)
	if err != nil {
		return nil, err
	}
	_, byID, err := b.names(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]carddav.AddressObject, 0, len(cs))
	for _, c := range cs {
		r := byID[c.ID]
		name := r.name
		if name == "" {
			name = c.ID + ".vcf"
		}
		out = append(out, toAddress(bookPath()+name, c, r.uid))
	}
	return out, nil
}

func (b *cardBackend) lookup(ctx context.Context, name string) (*crm.Contact, string, error) {
	byName, _, err := b.names(ctx)
	if err != nil {
		return nil, "", err
	}
	id, ok := byName[name]
	if !ok {
		id = strings.TrimSuffix(name, ".vcf")
	}
	w := whoFrom(ctx)
	c, err := b.s.crm.GetContact(ctx, w.org, w.subjects, id)
	if err != nil {
		return nil, id, nil // not there, or not this person's to see: the same answer
	}
	return c, id, nil
}

func (b *cardBackend) GetAddressObject(ctx context.Context, p string, req *carddav.AddressDataRequest) (*carddav.AddressObject, error) {
	name, ok := parseCardPath(p)
	if !ok || name == "" {
		return nil, webdav.NewHTTPError(http.StatusNotFound, errors.New("no such contact"))
	}
	c, _, err := b.lookup(ctx, name)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, webdav.NewHTTPError(http.StatusNotFound, errors.New("no such contact"))
	}
	_, byID, err := b.names(ctx)
	if err != nil {
		return nil, err
	}
	o := toAddress(bookPath()+name, c, byID[c.ID].uid)
	return &o, nil
}

func (b *cardBackend) ListAddressObjects(ctx context.Context, p string, req *carddav.AddressDataRequest) ([]carddav.AddressObject, error) {
	if name, ok := parseCardPath(p); !ok || name != "" {
		return nil, webdav.NewHTTPError(http.StatusNotFound, errors.New("no such address book"))
	}
	return b.objects(ctx)
}

func (b *cardBackend) QueryAddressObjects(ctx context.Context, p string, q *carddav.AddressBookQuery) ([]carddav.AddressObject, error) {
	objs, err := b.ListAddressObjects(ctx, p, nil)
	if err != nil {
		return nil, err
	}
	// A query with no property filter asks for everything, which is how a client lists a whole address book.
	if q == nil || len(q.PropFilters) == 0 {
		if q != nil && q.Limit > 0 && q.Limit < len(objs) {
			objs = objs[:q.Limit]
		}
		return objs, nil
	}
	return carddav.Filter(q, objs)
}

func (b *cardBackend) PutAddressObject(ctx context.Context, p string, card vcard.Card, opts *carddav.PutAddressObjectOptions) (*carddav.AddressObject, error) {
	w := whoFrom(ctx)
	name, ok := parseCardPath(p)
	if !ok || name == "" || !strings.HasSuffix(name, ".vcf") {
		return nil, webdav.NewHTTPError(http.StatusNotFound, errors.New("no such address book"))
	}
	old, id, err := b.lookup(ctx, name)
	if err != nil {
		return nil, err
	}
	uid := card.Value(vcard.FieldUID)
	if opts != nil {
		if opts.IfNoneMatch.IsWildcard() && old != nil {
			return nil, webdav.NewHTTPError(http.StatusPreconditionFailed, errors.New("it exists"))
		}
		if old != nil && opts.IfMatch.IsSet() {
			if m, merr := opts.IfMatch.MatchETag(contactETag(old, uid)); merr != nil || !m {
				return nil, webdav.NewHTTPError(http.StatusPreconditionFailed, errors.New("it changed"))
			}
		}
	}
	in := fromCard(card)
	var saved *crm.Contact
	if old == nil {
		saved, err = b.s.crm.CreateContact(ctx, w.org, w.subjects, in)
	} else {
		// What a phone does not carry stays: the company and the notes it did not send.
		in.ID, in.CompanyID, in.CompanyName = old.ID, old.CompanyID, old.CompanyName
		if card.Value(vcard.FieldNote) == "" {
			in.Notes = old.Notes
		}
		if err = b.s.crm.UpdateContact(ctx, w.org, w.subjects, in); err == nil {
			saved, err = b.s.crm.GetContact(ctx, w.org, w.subjects, old.ID)
		}
		_ = id
	}
	if err != nil {
		code := http.StatusForbidden
		switch {
		case errors.Is(err, crm.ErrInvalid), errors.Is(err, crm.ErrDuplicate):
			code = http.StatusConflict
		}
		return nil, webdav.NewHTTPError(code, err)
	}
	if err := (&calBackend{s: b.s}).remember(ctx, "contact", name, saved.ID, uid); err != nil {
		return nil, err
	}
	o := toAddress(bookPath()+name, saved, uid)
	return &o, nil
}

func (b *cardBackend) DeleteAddressObject(ctx context.Context, p string) error {
	w := whoFrom(ctx)
	name, ok := parseCardPath(p)
	if !ok || name == "" {
		return webdav.NewHTTPError(http.StatusNotFound, errors.New("no such contact"))
	}
	c, id, err := b.lookup(ctx, name)
	if err != nil {
		return err
	}
	if c == nil {
		return webdav.NewHTTPError(http.StatusNotFound, errors.New("no such contact"))
	}
	if err := b.s.crm.DeleteContact(ctx, w.org, w.subjects, id); err != nil {
		return webdav.NewHTTPError(http.StatusForbidden, err)
	}
	(&calBackend{s: b.s}).forget(ctx, "contact", id)
	return nil
}

func contactETag(c *crm.Contact, uid string) string {
	h := sha1.Sum([]byte(fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s|%s|%d", c.ID, uid, c.Name, c.Email, c.Phone, c.Title, c.Notes, c.CompanyName, c.UpdatedAt.UnixNano())))
	return fmt.Sprintf("%x", h[:8])
}

func toAddress(p string, c *crm.Contact, uid string) carddav.AddressObject {
	if uid == "" {
		uid = c.ID
	}
	card := vcard.Card{}
	card.SetValue(vcard.FieldVersion, "3.0")
	card.SetValue(vcard.FieldUID, uid)
	card.SetValue(vcard.FieldFormattedName, c.Name)
	given, family := splitName(c.Name)
	card.SetName(&vcard.Name{FamilyName: family, GivenName: given})
	if c.Email != "" {
		card.SetValue(vcard.FieldEmail, c.Email)
	}
	if c.Phone != "" {
		card.SetValue(vcard.FieldTelephone, c.Phone)
	}
	if c.Title != "" {
		card.SetValue(vcard.FieldTitle, c.Title)
	}
	if c.CompanyName != "" {
		card.SetValue(vcard.FieldOrganization, c.CompanyName)
	}
	if c.Notes != "" {
		card.SetValue(vcard.FieldNote, c.Notes)
	}
	mod := c.UpdatedAt
	if mod.IsZero() {
		mod = time.Unix(0, 0).UTC()
	}
	return carddav.AddressObject{Path: p, ModTime: mod, ETag: contactETag(c, uid), Card: card}
}

func splitName(full string) (given, family string) {
	full = strings.TrimSpace(full)
	i := strings.LastIndex(full, " ")
	if i < 0 {
		return full, ""
	}
	return full[:i], full[i+1:]
}

func fromCard(card vcard.Card) crm.Contact {
	name := strings.TrimSpace(card.PreferredValue(vcard.FieldFormattedName))
	if name == "" {
		if n := card.Name(); n != nil {
			name = strings.TrimSpace(strings.Join([]string{n.GivenName, n.FamilyName}, " "))
		}
	}
	if name == "" {
		name = strings.TrimSpace(card.PreferredValue(vcard.FieldOrganization))
	}
	return crm.Contact{
		Name:  name,
		Email: strings.TrimSpace(card.PreferredValue(vcard.FieldEmail)),
		Phone: strings.TrimSpace(card.PreferredValue(vcard.FieldTelephone)),
		Title: strings.TrimSpace(card.PreferredValue(vcard.FieldTitle)),
		Notes: strings.TrimSpace(card.PreferredValue(vcard.FieldNote)),
	}
}
