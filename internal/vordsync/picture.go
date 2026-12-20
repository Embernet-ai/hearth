package vordsync

// The picture on a Vord identity. A person has one picture; it lives in Hearth's store and Vord holds its address in the standard
// `picture` attribute, which Vord's profile scope already turns into the OIDC `picture` claim. Every app that signs in through Vord
// therefore gets it, and because the address is the same for the life of the account a new picture shows everywhere without anybody
// signing in again.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// PictureAttribute is the Vord user attribute, named by OIDC.
const PictureAttribute = "picture"

type userRep map[string]any

// SetPicture makes the picture attribute of the Vord account with this email equal to address (empty removes it). It reads the whole account
// and writes it back with only that attribute changed, because Vord's user profile treats an attribute left out of a write as removed. It
// returns changed=false, and writes nothing, when the account already says that. A missing account is not an error: the person has not
// signed in yet and the next pass picks them up.
func (s *Service) SetPicture(ctx context.Context, email, address string) (changed bool, err error) {
	id, err := s.userID(ctx, email)
	if err != nil {
		return false, err
	}
	if id == "" {
		return false, nil
	}
	var u userRep
	if err := s.call(ctx, http.MethodGet, "/users/"+url.PathEscape(id), nil, &u); err != nil {
		return false, err
	}
	attrs, _ := u["attributes"].(map[string]any)
	if attrs == nil {
		attrs = map[string]any{}
	}
	if cur := firstString(attrs[PictureAttribute]); cur == address {
		return false, nil
	}
	if address == "" {
		delete(attrs, PictureAttribute)
	} else {
		attrs[PictureAttribute] = []string{address}
	}
	u["attributes"] = attrs
	if err := s.call(ctx, http.MethodPut, "/users/"+url.PathEscape(id), u, nil); err != nil {
		return false, err
	}
	return true, nil
}

func firstString(v any) string {
	if l, ok := v.([]any); ok && len(l) > 0 {
		if s, ok := l[0].(string); ok {
			return s
		}
	}
	if l, ok := v.([]string); ok && len(l) > 0 {
		return l[0]
	}
	return ""
}

// PictureAddress is the one address a person's picture has: the same for the life of the account, so a change needs no one to sign in again.
// base is Hearth's public address and sub the account's Vord subject.
func PictureAddress(base, sub string) (string, error) {
	sub = strings.TrimSpace(sub)
	if sub == "" || strings.ContainsAny(sub, "/?#% ") {
		return "", errors.New("vordsync: no usable subject for a picture address")
	}
	return fmt.Sprintf("%s/avatars/%s", strings.TrimRight(base, "/"), sub), nil
}
