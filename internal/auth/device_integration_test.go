package auth

import (
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

// A device token stands in for the session, and only a device token does: an integration's API token must not open the web routes.
func TestOnlyADeviceTokenStandsInForASession(t *testing.T) {
	f := newOIDCFx(t, false)
	pid := uuid.NewString()
	if _, err := f.db.Exec(t.Context(), `INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Dev')`, pid, f.org); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = f.db.Exec(t.Context(), `DELETE FROM api_tokens WHERE principal_id=$1`, pid)
		_, _ = f.db.Exec(t.Context(), `DELETE FROM principals WHERE id=$1`, pid)
	})
	add := func(secret, kind string) {
		sum := sha256.Sum256([]byte(secret))
		if _, err := f.db.Exec(t.Context(), `INSERT INTO api_tokens (id, org_id, principal_id, name, hash, scopes, kind) VALUES ($1,$2,$3,'t',$4,'{write}',$5)`,
			uuid.NewString(), f.org, pid, sum[:], kind); err != nil {
			t.Fatal(err)
		}
	}
	add("hearth_api_device1", "device")
	add("hearth_api_apikey1", "api")

	svc := f.svc
	who := func(tok string) *Identity {
		var got *Identity
		h := svc.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = From(r.Context()) }))
		r := httptest.NewRequest(http.MethodGet, "/chat/api/unread", nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		h.ServeHTTP(httptest.NewRecorder(), r)
		return got
	}
	if id := who("hearth_api_device1"); id == nil || id.PrincipalID != pid || id.DeviceToken == "" {
		t.Errorf("device token resolved to %+v", id)
	}
	if id := who("hearth_api_apikey1"); id != nil {
		t.Errorf("an api token opened a web route: %+v", id)
	}
	if id := who("hearth_api_nothing"); id != nil {
		t.Errorf("an unknown token opened a web route: %+v", id)
	}
}
