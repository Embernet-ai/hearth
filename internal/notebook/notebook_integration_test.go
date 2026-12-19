package notebook_test

// The Notebook against a real Postgres, search and documents, with a model server that speaks the OpenAI API. The point of
// the test is the one promise that matters: a person is never answered from a document they cannot open.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/assistant"
	"github.com/Embernet-ai/hearth/internal/authz"
	"github.com/Embernet-ai/hearth/internal/docs"
	"github.com/Embernet-ai/hearth/internal/notebook"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/search"
)

func TestAnswersOnlyFromWhatThePersonMayOpen(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pools.Close)
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	if err := pg.Migrate(ctx, pools, log); err != nil {
		t.Fatal(err)
	}
	az := authz.New(pools.Web)
	org, alice, bob := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pools.Web.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO orgs (id, slug, name) VALUES ($1,$2,'Notebook Test')`, org, "nb-"+org[:8])
	for n, id := range map[string]string{"Alice": alice, "Bob": bob} {
		exec(`INSERT INTO principals (id, org_id, kind, display_name) VALUES ($1,$2,'user',$3)`, id, org, n)
	}
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM notebook_answers WHERE org_id=$1`, `DELETE FROM notebook_chunks WHERE org_id=$1`, `SELECT audit_purge_org($1)`, `DELETE FROM outbox WHERE org_id=$1`,
			`DELETE FROM grants WHERE org_id=$1`, `DELETE FROM document_versions WHERE document_id IN (SELECT id FROM documents WHERE org_id=$1)`,
			`DELETE FROM documents WHERE org_id=$1`, `DELETE FROM principals WHERE org_id=$1`, `DELETE FROM orgs WHERE id=$1`} {
			_, _ = pools.Web.Exec(context.Background(), q, org)
		}
	})
	as, _ := az.SubjectsFor(ctx, org, alice)
	bs, _ := az.SubjectsFor(ctx, org, bob)
	dsvc := docs.New(pools.Web, az)
	open, err := dsvc.Create(ctx, org, as, docs.CreateParams{Kind: docs.KindDoc, Title: "Gearbox runbook", Body: "The gearbox on line three takes a torque check of 85 Nm every shift."})
	if err != nil {
		t.Fatal(err)
	}
	secret, err := dsvc.Create(ctx, org, as, docs.CreateParams{Kind: docs.KindDoc, Title: "Salary review", Body: "The gearbox technician salary review sets pay at 91000 dollars."})
	if err != nil {
		t.Fatal(err)
	}
	// Bob may read the runbook and nothing else of Alice's.
	exec(`INSERT INTO grants (id, org_id, entity_type, entity_id, subject_key, level, granted_by) VALUES (gen_random_uuid(), $1, 'document', $2, $3, 'view', $4)`,
		org, open.ID, "principal:"+bob, alice)
	bs, _ = az.SubjectsFor(ctx, org, bob)

	var mu sync.Mutex
	var prompts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		prompts = append(prompts, string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/embeddings") {
			var in struct{ Input []string }
			_ = json.Unmarshal(b, &in)
			var data []map[string]any
			for i, s := range in.Input {
				v := []float32{0.1, 0.1, 0.1}
				if strings.Contains(strings.ToLower(s), "torque") {
					v = []float32{1, 0, 0}
				}
				if strings.Contains(strings.ToLower(s), "salary") {
					v = []float32{0.95, 0.2, 0}
				}
				data = append(data, map[string]any{"index": i, "embedding": v})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": "A torque check of 85 Nm every shift [1]."}}}, "usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 8}})
	}))
	defer srv.Close()
	svc, err := notebook.New(assistant.New(assistant.Config{BaseURL: srv.URL, Model: "chat", EmbedModel: "embed"}),
		search.New(nil, search.NewPostgres(pools.Web)), dsvc, pools.Web,
		func(context.Context, string, string, string, map[string]any) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	q := "What torque check does the gearbox on line three need?"

	ans, err := svc.Ask(ctx, org, bob, bs, q)
	if err != nil {
		t.Fatal(err)
	}
	if ans.Ranked != "meaning" {
		t.Fatalf("ranked by %q, want meaning", ans.Ranked)
	}
	if len(ans.Sources) != 1 || ans.Sources[0].EntityID != open.ID || !ans.Sources[0].Cited || ans.Sources[0].Link != "/documents/"+open.ID {
		t.Fatalf("sources %+v", ans.Sources)
	}
	mu.Lock()
	all := strings.Join(prompts, "\n")
	mu.Unlock()
	if strings.Contains(all, "91000") || strings.Contains(all, "Salary review") {
		t.Fatal("a document Bob may not open reached the model")
	}
	// Alice may open both, so both are candidates for her.
	ans2, err := svc.Ask(ctx, org, alice, as, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(ans2.Sources) == 0 {
		t.Fatalf("Alice's sources %+v", ans2.Sources)
	}
	mu.Lock()
	all = strings.Join(prompts, "\n")
	mu.Unlock()
	if !strings.Contains(all, "91000") {
		t.Fatal("Alice may open the salary review, so it should have been a candidate for her")
	}
	_ = secret
	// A question nobody's documents speak to gets no answer from the model, only the plain note.
	none, err := svc.Ask(ctx, org, bob, bs, "Who won the regatta?")
	if err != nil || len(none.Sources) != 0 || !strings.Contains(none.Text, "found nothing") {
		t.Fatalf("no-answer case: %v %+v", err, none)
	}
	// Bob's history is his own.
	h, err := svc.History(ctx, org, bob, 10)
	if err != nil || len(h) != 2 {
		t.Fatalf("history %v %d", err, len(h))
	}
	ha, _ := svc.History(ctx, org, alice, 10)
	if len(ha) != 1 {
		t.Fatalf("Alice's history %d", len(ha))
	}
	// The passages were kept by their text: asking again embeds only the question.
	var kept int
	if err := pools.Web.QueryRow(ctx, `SELECT count(*) FROM notebook_chunks WHERE org_id=$1`, org).Scan(&kept); err != nil || kept < 2 {
		t.Fatalf("kept vectors %d %v", kept, err)
	}
}
