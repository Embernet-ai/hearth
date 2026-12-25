package scripting

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

type fakeHost struct{ got []string }

func (h *fakeHost) Call(_ context.Context, name string, args json.RawMessage) (any, error) {
	h.got = append(h.got, name)
	switch name {
	case "store.get":
		return "kept", nil
	case "session.user":
		return map[string]string{"name": "Pat"}, nil
	}
	return nil, nil
}

func run(t *testing.T, code, fn string, granted ...string) Result {
	t.Helper()
	g := map[string]bool{}
	for _, s := range granted {
		g[s] = true
	}
	l := LimitsMenu
	l.Timeout = 3 * time.Second
	return Run(context.Background(), Request{Files: []File{{Name: "Code.js", Code: code}}, Function: fn, Granted: g, Host: &fakeHost{}, Limits: l})
}

func TestRunsFunctionWithArgsAndReturns(t *testing.T) {
	g := map[string]bool{}
	r := Run(context.Background(), Request{Files: []File{{Name: "a.js", Code: `function add(a, b) { console.log("sum", a + b); return {n: a + b, ok: [1,2].map(x => x * 2)}; }`}},
		Function: "add", Args: []any{2, 3}, Granted: g, Limits: LimitsMenu})
	if r.Err != nil || string(r.Value) != `{"n":5,"ok":[2,4]}` {
		t.Fatalf("%+v %s", r.Err, r.Value)
	}
	if len(r.Logs) != 1 || r.Logs[0].Text != "sum 5" {
		t.Fatalf("logs %+v", r.Logs)
	}
}

func TestInfiniteLoopIsStopped(t *testing.T) {
	start := time.Now()
	r := run(t, `function f() { while (true) {} }`, "f")
	if r.Err == nil || r.Err.Kind != ErrKindTimeout {
		t.Fatalf("%+v", r.Err)
	}
	if time.Since(start) > 8*time.Second {
		t.Fatal("took too long")
	}
}

func TestMemoryIsCapped(t *testing.T) {
	// big pieces, so the cap is reached in a few steps even on a slow runner with the race detector on
	l := LimitsMenu
	l.Timeout = 30 * time.Second
	r := Run(context.Background(), Request{Files: []File{{Name: "Code.js", Code: `function f() { let a = []; for (;;) a.push(new ArrayBuffer(8 << 20)); }`}}, Function: "f", Limits: l})
	if r.Err == nil || r.Err.Kind != ErrKindMemory {
		t.Fatalf("%+v", r.Err)
	}
}

func TestNoAmbientAuthority(t *testing.T) {
	for _, g := range []string{"fetch", "XMLHttpRequest", "WebSocket", "process", "require", "std", "os", "setTimeout", "setInterval", "importScripts", "print", "scriptArgs", "__host", "__log", "__ui"} {
		r := run(t, `function f() { return typeof `+g+`; }`, "f")
		if r.Err != nil || string(r.Value) != `"undefined"` {
			t.Fatalf("%s reachable: %+v %s", g, r.Err, r.Value)
		}
	}
	// the engine's own std and os modules are not loadable either
	for _, m := range []string{"std", "os"} {
		r := run(t, `async function f() { return Object.keys(await import("`+m+`")); }`, "f")
		if r.Err == nil {
			t.Fatalf("module %s imported: %s", m, r.Value)
		}
	}
	r := run(t, `function f() { const AF = Object.getPrototypeOf(async function(){}).constructor; return typeof AF }`, "f")
	if r.Err != nil {
		t.Fatalf("%+v", r.Err)
	}
}

func TestHostCallsNeedAScope(t *testing.T) {
	h := &fakeHost{}
	RegisterHost(ScopeDocRead, "test.read")
	code := `function f() { return __call("test.read"); }`
	r := Run(context.Background(), Request{Files: []File{{Name: "a.js", Code: code}}, Function: "f", Granted: map[string]bool{}, Host: h, Limits: LimitsMenu})
	if r.Err == nil || r.Err.Kind != ErrKindPermission || r.Err.Need != ScopeDocRead {
		t.Fatalf("%+v", r.Err)
	}
	if len(h.got) != 0 {
		t.Fatal("host was reached without the scope")
	}
	r = Run(context.Background(), Request{Files: []File{{Name: "a.js", Code: code}}, Function: "f", Granted: map[string]bool{ScopeDocRead: true}, Host: h, Limits: LimitsMenu})
	if r.Err != nil || len(h.got) != 1 {
		t.Fatalf("%+v %v", r.Err, h.got)
	}
}

func TestUnknownCallIsRefused(t *testing.T) {
	r := run(t, `function f() { return __call("fs.readFile", ["/etc/passwd"]); }`, "f", AllScopes...)
	if r.Err == nil || !strings.Contains(r.Err.Message, "unknown call") {
		t.Fatalf("%+v", r.Err)
	}
}

func TestUIIsAScope(t *testing.T) {
	code := `function f() { UI.alert("hi"); UI.menu("Mine").item("Run", "go").add(); }`
	if r := run(t, code, "f"); r.Err == nil || r.Err.Need != ScopeUI {
		t.Fatalf("%+v", r.Err)
	}
	r := run(t, code, "f", ScopeUI)
	if r.Err != nil || len(r.UI) != 2 {
		t.Fatalf("%+v %v", r.Err, r.UI)
	}
	var m struct {
		Type  string
		Name  string
		Items []struct{ Label, Fn string }
	}
	_ = json.Unmarshal(r.UI[1], &m)
	if m.Type != "menu" || m.Items[0].Fn != "go" {
		t.Fatalf("%s", r.UI[1])
	}
}

func TestCallLimit(t *testing.T) {
	l := LimitsMenu
	l.MaxCalls = 10
	r := Run(context.Background(), Request{Files: []File{{Name: "a.js", Code: `function f() { for (let i = 0; i < 100; i++) Utilities.uuid(); }`}}, Function: "f", Limits: l})
	if r.Err == nil || r.Err.Kind != ErrKindLimit {
		t.Fatalf("%+v", r.Err)
	}
}

func TestLogLimit(t *testing.T) {
	l := LimitsMenu
	l.MaxLogBytes = 100
	r := Run(context.Background(), Request{Files: []File{{Name: "a.js", Code: `function f() { for (let i = 0; i < 1000; i++) console.log("0123456789"); }`}}, Function: "f", Limits: l})
	n := 0
	for _, l := range r.Logs {
		n += len(l.Text)
	}
	if n > 140 {
		t.Fatalf("log was %d bytes", n)
	}
}

func TestMissingFunctionAndSyntax(t *testing.T) {
	if r := run(t, `function f() {}`, "g"); r.Err == nil || r.Err.Kind != ErrKindMissing {
		t.Fatalf("%+v", r.Err)
	}
	if r := run(t, `function f( {`, "f"); r.Err == nil || r.Err.Kind != ErrKindSyntax {
		t.Fatalf("%+v", r.Err)
	}
	if r := run(t, `function f() { throw new Error("boom") }`, "f"); r.Err == nil || !strings.Contains(r.Err.Message, "boom") {
		t.Fatalf("%+v", r.Err)
	}
}

func TestUtilities(t *testing.T) {
	r := run(t, `function f() { return [Utilities.sha256("a"), Utilities.base64Encode("hi"), Utilities.formatDate(new Date("2026-12-25T15:04:05Z"), "America/New_York", "yyyy-MM-dd HH:mm"), Utilities.parseCsv("a,b\n1,2"), Utilities.formatCsv([[1,"x,y"]], ",")]; }`, "f")
	want := `["ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb","aGk=","2026-12-25 10:04",[["a","b"],["1","2"]],"1,\"x,y\"\n"]`
	if r.Err != nil || string(r.Value) != want {
		t.Fatalf("%+v %s", r.Err, r.Value)
	}
}

func TestSourceLimit(t *testing.T) {
	l := LimitsMenu
	l.MaxSource = 10
	r := Run(context.Background(), Request{Files: []File{{Name: "a.js", Code: strings.Repeat("a", 20)}}, Limits: l})
	if r.Err == nil || r.Err.Kind != ErrKindLimit {
		t.Fatalf("%+v", r.Err)
	}
}
