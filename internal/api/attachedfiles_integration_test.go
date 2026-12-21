package api_test

// The attached-files route for installed clients (Halyard's Files): every stored file the caller may see, with who put it there and what it
// hangs on, and only through the parent's own access. A web page stored in place of a lost attachment is left out unless asked for.

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/docs"
)

func TestAttachedFilesOverTheAPIShowAuthorAndParent(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	alice := f.subj(t, f.alice)
	task, err := f.docs.Create(ctx, f.org, alice, docs.CreateParams{Kind: docs.KindTask, Title: "Replace the belt"})
	if err != nil {
		t.Fatal(err)
	}
	store := func(name, ctype string, size int64) string {
		id := uuid.NewString()
		if _, err := f.pools.Web.Exec(ctx, `
			INSERT INTO files (id, org_id, storage_key, filename, content_type, size_bytes, sha256, uploaded_by)
			VALUES ($1,$2,$3,$4,$5,$6,decode(repeat('00',32),'hex'),$7)`, id, f.org, "test/"+id, name, ctype, size, f.alice); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = f.pools.Web.Exec(ctx, `DELETE FROM entity_links WHERE to_id=$1`, id)
			_, _ = f.pools.Web.Exec(ctx, `DELETE FROM files WHERE id=$1`, id)
		})
		return id
	}
	photo := store("belt.png", "image/png", 2048)
	standin := store("belt-manual.pdf", "text/html; charset=utf-8", 434000)
	for _, id := range []string{photo, standin} {
		if err := f.docs.Attach(ctx, f.org, alice, task.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	aliceTok, bobTok := f.token(t, f.alice, "read"), f.token(t, f.bob, "read")

	code, b, _ := rawCall(t, f, aliceTok, "GET", "/v1/files/attached", "", nil)
	if code != http.StatusOK {
		t.Fatalf("list: %d %s", code, b)
	}
	var out struct {
		Files []struct {
			ID, Filename, Author string
			Size                 int64
			Parent               struct{ ID, Title, Kind string }
		}
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	var got *int
	for i, x := range out.Files {
		if x.ID == standin {
			t.Fatal("the stand-in page should be left out by default")
		}
		if x.ID == photo {
			got = &i
		}
	}
	if got == nil {
		t.Fatalf("the photo is not listed: %s", b)
	}
	p := out.Files[*got]
	if p.Filename != "belt.png" || p.Size != 2048 || p.Parent.ID != task.ID || p.Parent.Title != "Replace the belt" || p.Parent.Kind != docs.KindTask {
		t.Fatalf("the photo should hang on its task: %+v", p)
	}
	if p.Author == "" {
		t.Fatalf("the author is not named: %+v", p)
	}
	if code, b, _ := rawCall(t, f, aliceTok, "GET", "/v1/files/attached?stand_in=1", "", nil); code != http.StatusOK || !json.Valid(b) || !contains(string(b), standin) {
		t.Fatalf("stand_in=1 should bring the page back: %d %s", code, b)
	}

	// somebody who cannot open the task is shown none of its files
	if _, b, _ := rawCall(t, f, bobTok, "GET", "/v1/files/attached", "", nil); contains(string(b), photo) {
		t.Fatalf("bob cannot open the task but was shown its file: %s", b)
	}
	// and the file id alone opens nothing: the route asks the parent
	if code, _, _ := rawCall(t, f, bobTok, "GET", "/v1/documents/"+task.ID+"/attachments/"+photo, "", nil); code != http.StatusNotFound {
		t.Fatalf("a person with no grant read the file: %d", code)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
