package api_test

// The file routes for installed clients, against a real Postgres and object store: a PDF is added to a folder, listed with its
// author and size, read back byte for byte, replaced, and moved to another folder; a read token and a person with no grant are
// refused, as the page refuses them.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/api"
	"github.com/Embernet-ai/hearth/internal/files"
	"github.com/Embernet-ai/hearth/internal/plant"
	"github.com/Embernet-ai/hearth/internal/platform/blob"
)

func rawCall(t *testing.T, f *fx, token, method, path, ctype string, body []byte) (int, []byte, http.Header) {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	b, _ := io.ReadAll(rec.Body)
	return rec.Code, b, rec.Header()
}

func upload(t *testing.T, f *fx, token, title, space string, pdf []byte) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "report.pdf")
	_, _ = fw.Write(pdf)
	_ = mw.WriteField("title", title)
	if space != "" {
		_ = mw.WriteField("space_id", space)
	}
	_ = mw.Close()
	code, b, _ := rawCall(t, f, token, "POST", "/v1/files", mw.FormDataContentType(), buf.Bytes())
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return code, out
}

func TestFilesOverTheAPIBrowseOpenSaveAndMove(t *testing.T) {
	f := setup(t)
	endpoint := os.Getenv("TEST_GARAGE_ENDPOINT")
	if endpoint == "" {
		t.Skip("TEST_GARAGE_ENDPOINT not set")
	}
	ctx := context.Background()
	store, err := blob.Open(ctx, blob.Config{
		Endpoint: endpoint, AccessKey: os.Getenv("TEST_GARAGE_ACCESS_KEY"), SecretKey: os.Getenv("TEST_GARAGE_SECRET_KEY"),
		Region: "garage", Bucket: "hearth-test", PublicEndpoint: "files.example.test", PublicUseSSL: true,
	})
	if err != nil {
		t.Fatalf("object store: %v", err)
	}
	fs := files.New(f.pools.Web, store)
	pl := plant.New(f.pools.Web, f.az)

	admin := uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user','Ada Admin')`, admin, f.org)
	exec(`INSERT INTO capability_grants (org_id, principal_id, capability, granted_by) VALUES ($1,$2,'super_admin',$2)`, f.org, admin)
	t.Cleanup(func() {
		_, _ = f.pools.Web.Exec(ctx, `DELETE FROM entity_links WHERE org_id=$1`, f.org)
		_, _ = f.pools.Web.Exec(ctx, `DELETE FROM files WHERE org_id=$1`, f.org)
		_, _ = f.pools.Web.Exec(ctx, `DELETE FROM spaces WHERE org_id=$1`, f.org)
		_, _ = f.pools.Web.Exec(ctx, `DELETE FROM capability_grants WHERE org_id=$1`, f.org)
	})

	adminTok := f.token(t, admin, "write")
	readTok := f.token(t, admin, "read")
	bobTok := f.token(t, f.bob, "write")

	// Not switched on: 404, never a half answer.
	if code, _, _ := rawCall(t, f, adminTok, "GET", "/v1/documents/"+uuid.NewString()+"/file", "", nil); code != http.StatusNotFound {
		t.Fatalf("file route before it is switched on: %d", code)
	}
	f.svc.WithSpaces(pl).WithFiles(fs, f.docs)
	f.handler = f.svc.Routes()

	mk := func(name string, parent *string) string {
		sp, err := pl.CreateSpace(ctx, f.org, f.subj(t, admin), name, "", parent)
		if err != nil {
			t.Fatalf("space %s: %v", name, err)
		}
		return sp.ID
	}
	ops, qa := mk("Operations", nil), mk("Quality", nil)

	pdf := []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n")
	code, doc := upload(t, f, adminTok, "Shift report", ops, pdf)
	if code != http.StatusCreated {
		t.Fatalf("upload: %d %v", code, doc)
	}
	id := doc["id"].(string)

	// Refusals: a read token, a non-PDF, and a person with no grant.
	if code, _ := upload(t, f, readTok, "x", ops, pdf); code != http.StatusForbidden {
		t.Errorf("a read token uploaded: %d", code)
	}
	if code, _ := upload(t, f, adminTok, "x", ops, []byte("not a pdf")); code != http.StatusBadRequest {
		t.Errorf("a non-PDF was accepted: %d", code)
	}
	if code, _, _ := rawCall(t, f, bobTok, "GET", "/v1/documents/"+id+"/file", "", nil); code != http.StatusNotFound {
		t.Errorf("a person with no grant read the file: %d", code)
	}

	// The list names the author and the size, and filters by folder.
	code, _, raw := f.call(t, adminTok, "GET", "/v1/documents?kind=pdf&space_id="+ops, nil)
	if code != http.StatusOK {
		t.Fatalf("list: %d", code)
	}
	var listed struct {
		Documents []map[string]any `json:"documents"`
	}
	_ = json.Unmarshal([]byte(raw), &listed)
	if len(listed.Documents) != 1 || listed.Documents[0]["author"] != "Ada Admin" || int(listed.Documents[0]["size"].(float64)) != len(pdf) {
		t.Fatalf("list wrong: %s", raw)
	}
	if _, _, raw := f.call(t, adminTok, "GET", "/v1/documents?kind=pdf&space_id="+qa, nil); bytes.Contains([]byte(raw), []byte(id)) {
		t.Errorf("the other folder lists it: %s", raw)
	}

	// Read it back byte for byte.
	code, got, hdr := rawCall(t, f, adminTok, "GET", "/v1/documents/"+id+"/file", "", nil)
	if code != http.StatusOK || !bytes.Equal(got, pdf) || hdr.Get("X-Content-SHA256") == "" {
		t.Fatalf("download: %d %q", code, got)
	}

	// Save it back: the new bytes are what the next read returns.
	pdf2 := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("x"), 500)...)
	if code, _, _ := rawCall(t, f, adminTok, "PUT", "/v1/documents/"+id+"/file", "application/pdf", pdf2); code != http.StatusOK {
		t.Fatalf("replace: %d", code)
	}
	if code, got, _ := rawCall(t, f, adminTok, "GET", "/v1/documents/"+id+"/file", "", nil); code != http.StatusOK || !bytes.Equal(got, pdf2) {
		t.Fatalf("read after save: %d len %d", code, len(got))
	}
	if code, _, _ := rawCall(t, f, readTok, "PUT", "/v1/documents/"+id+"/file", "application/pdf", pdf2); code != http.StatusForbidden {
		t.Errorf("a read token saved a file: %d", code)
	}

	// The list weighs the file that is there now, not the one it replaced.
	if _, _, raw := f.call(t, adminTok, "GET", "/v1/documents?kind=pdf&space_id="+ops, nil); !bytes.Contains([]byte(raw), []byte(fmt.Sprintf(`"size":%d`, len(pdf2)))) {
		t.Errorf("the list still weighs the old file: %s", raw)
	}

	// Move it to another folder.
	if code, _, _ := f.call(t, adminTok, "POST", "/v1/documents/"+id+"/move", map[string]any{"space_id": qa}); code != http.StatusOK {
		t.Fatalf("move: %d", code)
	}
	_, _, raw = f.call(t, adminTok, "GET", "/v1/documents?kind=pdf&space_id="+qa, nil)
	if !bytes.Contains([]byte(raw), []byte(id)) {
		t.Errorf("not in the new folder: %s", raw)
	}
	_ = api.ScopeWrite
}
