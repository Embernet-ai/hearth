package vordsync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeVord answers the three calls SetPicture makes and keeps the one user it knows.
func fakeVord(t *testing.T, user map[string]any, puts *int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/protocol/openid-connect/token"):
			_, _ = w.Write([]byte(`{"access_token":"t","expires_in":300}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/users"):
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": "u1", "email": "Ann@Example.com"}})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/users/u1"):
			_ = json.NewEncoder(w).Encode(user)
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/users/u1"):
			*puts++
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			for k, v := range in {
				user[k] = v
			}
			w.WriteHeader(204)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestSetPictureWritesOnlyThePictureAndOnlyWhenItChanges(t *testing.T) {
	user := map[string]any{"id": "u1", "email": "ann@example.com", "firstName": "Ann", "attributes": map[string]any{"hd": []any{"example.com"}}}
	puts := 0
	srv := fakeVord(t, user, &puts)
	defer srv.Close()
	svc := New(nil, Config{AdminURL: srv.URL, Realm: "fireball", ClientID: "c", ClientSecret: "s"}, nil)
	ctx := context.Background()

	addr, err := PictureAddress("https://hearth.example.com/", "u1")
	if err != nil || addr != "https://hearth.example.com/avatars/u1" {
		t.Fatalf("address %q %v", addr, err)
	}
	if ch, err := svc.SetPicture(ctx, "ann@example.com", addr); err != nil || !ch {
		t.Fatalf("first write: changed=%v err=%v", ch, err)
	}
	attrs := user["attributes"].(map[string]any)
	if firstString(attrs["picture"]) != addr || firstString(attrs["hd"]) != "example.com" || user["firstName"] != "Ann" {
		t.Fatalf("the write lost or changed something else: %v", user)
	}
	if ch, err := svc.SetPicture(ctx, "ann@example.com", addr); err != nil || ch || puts != 1 {
		t.Fatalf("a second identical write should do nothing: changed=%v puts=%d err=%v", ch, puts, err)
	}
	if ch, err := svc.SetPicture(ctx, "ann@example.com", ""); err != nil || !ch {
		t.Fatalf("remove: %v %v", ch, err)
	}
	if _, has := user["attributes"].(map[string]any)["picture"]; has {
		t.Fatal("the picture was not removed")
	}
}

func TestPictureAddressRefusesAnUnusableSubject(t *testing.T) {
	for _, sub := range []string{"", "a/b", "a?b", " "} {
		if _, err := PictureAddress("https://h", sub); err == nil {
			t.Errorf("%q should be refused", sub)
		}
	}
}
