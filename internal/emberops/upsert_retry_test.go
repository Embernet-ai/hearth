package emberops_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Embernet-ai/hearth/internal/emberops"
)

// EmberOPS answered the sync job with a 502 while it restarted and with a deadlock while another worker held the same
// contact, and one such answer stopped the whole run. An upsert is keyed on the Hearth id, so sending it again is safe;
// an insert is not, and still goes once.
func retryServer(t *testing.T, fail int32, status int, body string) (*emberops.Client, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) <= fail {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":{"name":"CUST-1","created":true,"modified":"m"}}`))
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return emberops.New(emberops.Config{BaseURL: u, Service: emberops.StaticToken("svc-tok"), ReadRetryWait: time.Millisecond}), &n
}

func TestAnUpsertSurvivesABadGatewayAndADeadlock(t *testing.T) {
	c, n := retryServer(t, 2, http.StatusBadGateway, "Bad Gateway")
	if _, err := c.Upsert(context.Background(), "Comment", "k1", map[string]any{"content": "x"}); err != nil {
		t.Fatalf("upsert after two bad gateways: %v", err)
	}
	if n.Load() != 3 {
		t.Errorf("%d calls, want 3", n.Load())
	}
	c, n = retryServer(t, 1, http.StatusInternalServerError, `{"exc_type":"QueryDeadlockError","exception":"frappe.exceptions.QueryDeadlockError: (1020, \"Record has changed since last read in table 'tabContact'; try restarting transaction\")"}`)
	if _, err := c.Upsert(context.Background(), "Contact", "k2", map[string]any{"first_name": "x"}); err != nil {
		t.Fatalf("upsert after a deadlock: %v", err)
	}
	c, n = retryServer(t, 2, http.StatusInternalServerError, "<html>\n  <head>\n    <title>Internal Server Error</title>\n  </head>\n  <body>\n    <h1><p>Internal Server Error</p></h1>\n  </body>\n</html>")
	if _, err := c.Upsert(context.Background(), "Comment", "k4", map[string]any{"content": "x"}); err != nil {
		t.Fatalf("upsert after the web server's bare 500 page: %v", err)
	}
	if n.Load() != 3 {
		t.Errorf("%d calls, want 3", n.Load())
	}
}

func TestAnUpsertThatEmberOpsRefusesIsNotRepeatedAndAnInsertNeverIs(t *testing.T) {
	c, n := retryServer(t, 9, http.StatusBadRequest, `{"exception":"ValidationError"}`)
	if _, err := c.Upsert(context.Background(), "Contact", "k3", map[string]any{}); err == nil {
		t.Fatal("a refused upsert must fail")
	}
	if n.Load() != 1 {
		t.Errorf("a refusal was sent %d times, want 1", n.Load())
	}
	c, n = retryServer(t, 9, http.StatusBadGateway, "Bad Gateway")
	if _, err := c.Insert(context.Background(), "Task", map[string]any{"subject": "x"}); err == nil {
		t.Fatal("an insert that got a 502 must fail")
	}
	if n.Load() != 1 {
		t.Errorf("an insert was sent %d times, want 1", n.Load())
	}
}

// The bare page can come after Frappe committed the write (an exception in application() after sync_database() reaches gunicorn), so only a write that sets
// fields is sent again. An insert gets the page once and fails, so it can never make a second record.
func TestAnUpdateIsSentAgainOnTheBarePageAndAnInsertIsNot(t *testing.T) {
	page := "<html>\n  <head>\n    <title>Internal Server Error</title>\n  </head>\n  <body>\n    <h1><p>Internal Server Error</p></h1>\n  </body>\n</html>"
	c, n := retryServer(t, 2, http.StatusInternalServerError, page)
	if _, err := c.Update(context.Background(), "Customer", "CUST-1", map[string]any{"disabled": 1}); err != nil {
		t.Fatalf("update after the bare page: %v", err)
	}
	if n.Load() != 3 {
		t.Errorf("update: %d calls, want 3", n.Load())
	}
	c, n = retryServer(t, 9, http.StatusInternalServerError, page)
	if _, err := c.Insert(context.Background(), "Task", map[string]any{"subject": "x"}); err == nil {
		t.Fatal("an insert that got the bare page must fail, not be resent")
	}
	if n.Load() != 1 {
		t.Errorf("insert: sent %d times, want 1", n.Load())
	}
	c, n = retryServer(t, 9, http.StatusInternalServerError, `{"exc_type":"ValidationError","exception":"x"}`)
	if err := c.Delete(context.Background(), "Task", "T-1"); err == nil {
		t.Fatal("a delete that got a Frappe 500 must fail")
	}
	if n.Load() != 1 {
		t.Errorf("delete: sent %d times, want 1", n.Load())
	}
}
