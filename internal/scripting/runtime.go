// Package scripting is Hearth's own script runtime for Sheets and Documents.
//
// Scripts are JavaScript, run by QuickJS compiled to WebAssembly on wazero. The guest has no ambient authority at all: no files, no
// network, no clock, no process. It reaches the outside only through the one checked bridge in this package, and every call on that bridge
// needs a scope the person granted. Memory has a hard cap, a run has a hard deadline that interrupts a tight loop, and the number of host
// calls and the size of the log are bounded. A run on the server cannot reach the page, the session or the cookies.
package scripting

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fastschema/qjs"
)

//go:embed prelude.js
var prelude string

//go:embed prelude_doc.js
var preludeDoc string

// warmOnce compiles the WebAssembly module the first time it is needed. Compiling takes most of a second (several under the race detector), so it is done
// outside any run's deadline: the first script after a start would otherwise spend its time budget on the compiler.
var warmOnce sync.Once

// Warm compiles the script engine now. A server calls it at start so no person waits for it.
func Warm() {
	warmOnce.Do(func() {
		// the same options a run uses: the compiled module is shared by them
		if rt, err := qjs.New(qjs.Option{MemoryLimit: 16 << 20, MaxExecutionTime: 60000, DisableFilesystem: true, Context: context.Background(), CloseOnContextDone: true}); err == nil {
			rt.Close()
		}
	})
}

// Limits bound one run.
type Limits struct {
	MemoryBytes int           // linear memory the guest may use
	Timeout     time.Duration // wall clock for the whole run, including time spent in host calls
	MaxCalls    int           // host calls
	MaxLogBytes int           // text the script may log
	MaxSource   int           // bytes of source, all files together
	MaxUI       int           // UI requests
}

// Default limits: Google's own 30 s for a trigger or a custom function, and 20 s for a person's menu run.
var (
	LimitsMenu    = Limits{MemoryBytes: 64 << 20, Timeout: 20 * time.Second, MaxCalls: 5000, MaxLogBytes: 256 << 10, MaxSource: 1 << 20, MaxUI: 50}
	LimitsTrigger = Limits{MemoryBytes: 64 << 20, Timeout: 30 * time.Second, MaxCalls: 5000, MaxLogBytes: 256 << 10, MaxSource: 1 << 20, MaxUI: 50}
	LimitsFunc    = Limits{MemoryBytes: 32 << 20, Timeout: 30 * time.Second, MaxCalls: 2000, MaxLogBytes: 16 << 10, MaxSource: 1 << 20, MaxUI: 0}
)

// File is one source file of a script project. Files are evaluated in order in one global scope.
type File struct {
	Name string `json:"name"`
	Code string `json:"code"`
}

// Host is what the document side gives a run. Call is reached only for a call the person has granted the scope for.
type Host interface {
	// Call runs one bridge call. args is the JSON array the script passed. The reply is marshalled to JSON for the script.
	Call(ctx context.Context, name string, args json.RawMessage) (any, error)
}

// Request is one run.
type Request struct {
	Files    []File
	Function string
	Args     []any
	Granted  map[string]bool // scopes the person has granted
	Host     Host
	Limits   Limits
}

// Log is one line the script wrote.
type Log struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

// Error kinds.
const (
	ErrKindScript     = "error"
	ErrKindTimeout    = "timeout"
	ErrKindMemory     = "memory"
	ErrKindPermission = "permission"
	ErrKindLimit      = "limit"
	ErrKindSyntax     = "syntax"
	ErrKindMissing    = "missing"
)

// RunError is why a run failed.
type RunError struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	// Need is the scope a permission error is missing, so the page can ask for it.
	Need string `json:"need,omitempty"`
}

func (e *RunError) Error() string { return e.Kind + ": " + e.Message }

// Result is what a run produced. UI holds the requests the script made, in order; the page draws them.
type Result struct {
	Value    json.RawMessage   `json:"value,omitempty"`
	Logs     []Log             `json:"logs,omitempty"`
	UI       []json.RawMessage `json:"ui,omitempty"`
	Calls    int               `json:"calls"`
	Duration time.Duration     `json:"duration"`
	Err      *RunError         `json:"error,omitempty"`
}

// Run runs one function of a script project and returns what happened. It never panics and never returns a Go error: a failed run is
// a Result with Err set, because a script failing is an outcome and not a fault of the server.
func Run(ctx context.Context, req Request) (res Result) {
	start := time.Now()
	defer func() { res.Duration = time.Since(start) }()
	Warm()
	lim := req.Limits
	if lim.Timeout <= 0 {
		lim = LimitsMenu
	}
	total := 0
	for _, f := range req.Files {
		total += len(f.Code)
	}
	if lim.MaxSource > 0 && total > lim.MaxSource {
		res.Err = &RunError{Kind: ErrKindLimit, Message: "the script is larger than the limit"}
		return
	}
	ctx, cancel := context.WithTimeout(ctx, lim.Timeout)
	defer cancel()

	rt, err := qjs.New(qjs.Option{
		MemoryLimit:        lim.MemoryBytes,
		MaxExecutionTime:   int(lim.Timeout / time.Millisecond),
		MaxStackSize:       1 << 20,
		DisableFilesystem:  true,
		Context:            ctx,
		CloseOnContextDone: true,
	})
	if err != nil {
		res.Err = &RunError{Kind: ErrKindScript, Message: "the script runtime did not start: " + err.Error()}
		return
	}
	defer func() {
		if r := recover(); r != nil {
			res.Err = &RunError{Kind: ErrKindScript, Message: fmt.Sprint("the runtime stopped: ", r)}
		}
		rt.Close()
	}()
	c := rt.Context()

	var calls atomic.Int64
	var logBytes int
	var denied *RunError
	c.SetFunc("__log", func(t *qjs.This) (*qjs.Value, error) {
		a := t.Args()
		if len(a) >= 2 && logBytes < lim.MaxLogBytes {
			txt := a[1].String()
			if logBytes+len(txt) > lim.MaxLogBytes {
				txt = txt[:lim.MaxLogBytes-logBytes] + " [log limit reached]"
			}
			logBytes += len(txt)
			res.Logs = append(res.Logs, Log{Level: a[0].String(), Text: txt})
		}
		return t.Context().NewUndefined(), nil
	})
	c.SetFunc("__ui", func(t *qjs.This) (*qjs.Value, error) {
		a := t.Args()
		if len(a) < 1 {
			return t.Context().NewUndefined(), nil
		}
		if !req.Granted[ScopeUI] {
			denied = &RunError{Kind: ErrKindPermission, Message: "this script needs permission to show menus and dialogs", Need: ScopeUI}
			return nil, errors.New(denied.Message)
		}
		if len(res.UI) >= lim.MaxUI {
			return nil, errors.New("too many dialogs and menus in one run")
		}
		res.UI = append(res.UI, json.RawMessage(a[0].String()))
		return t.Context().NewUndefined(), nil
	})
	c.SetFunc("__host", func(t *qjs.This) (*qjs.Value, error) {
		a := t.Args()
		if len(a) < 2 {
			return nil, errors.New("a host call needs a name and arguments")
		}
		name, args := a[0].String(), json.RawMessage(a[1].String())
		if int(calls.Add(1)) > lim.MaxCalls {
			denied = &RunError{Kind: ErrKindLimit, Message: "the script made too many calls"}
			return nil, errors.New(denied.Message)
		}
		scope, ok := ScopeFor(name)
		if !ok {
			return nil, fmt.Errorf("unknown call %q", name)
		}
		if scope != "" && !req.Granted[scope] {
			denied = &RunError{Kind: ErrKindPermission, Message: "this script needs permission: " + ScopeText[scope], Need: scope}
			return nil, errors.New(denied.Message)
		}
		var out any
		var err error
		if strings.HasPrefix(name, "util.") {
			out, err = utilCall(ctx, name, args)
		} else if req.Host != nil {
			out, err = req.Host.Call(ctx, name, args)
		} else {
			err = errors.New("no host")
		}
		if err != nil {
			return nil, err
		}
		if out == nil {
			return t.Context().NewString(""), nil
		}
		b, err := json.Marshal(out)
		if err != nil {
			return nil, err
		}
		return t.Context().NewString(string(b)), nil
	})
	finish := func(err error) {
		res.Calls = int(calls.Load())
		res.Err = classify(err, denied)
	}
	if v, err := c.Eval("prelude.js", qjs.Code(prelude)); err != nil {
		finish(err)
		return
	} else {
		v.Free()
	}
	if v, err := c.Eval("doc.js", qjs.Code(preludeDoc)); err != nil {
		finish(err)
		return
	} else {
		v.Free()
	}
	for _, f := range req.Files {
		v, err := c.Eval(f.Name, qjs.Code(f.Code))
		if err != nil {
			finish(err)
			if res.Err.Kind == ErrKindScript && strings.Contains(res.Err.Message, "SyntaxError") {
				res.Err.Kind = ErrKindSyntax
			}
			return
		}
		v.Free()
	}
	if req.Function != "" {
		argsJSON, err := json.Marshal(req.Args)
		if err != nil {
			finish(err)
			return
		}
		if len(req.Args) == 0 {
			argsJSON = []byte("[]")
		}
		fnJSON, _ := json.Marshal(req.Function)
		code := "globalThis.__invoke(" + string(fnJSON) + ", " + jsString(string(argsJSON)) + ")"
		v, err := c.Eval("run.js", qjs.Code(code))
		if err == nil && v.IsPromise() { // an async function: wait for it, it can only be waiting on the script's own work
			v, err = v.Await()
		}
		if err == nil {
			stringified, e2 := v.JSONStringify()
			v.Free()
			if e2 != nil {
				err = e2
			} else {
				if stringified != "" && stringified != "undefined" {
					res.Value = json.RawMessage(stringified)
				}
				finish(nil)
				return
			}
		}
		if err != nil {
			finish(err)
			if res.Err.Kind == ErrKindScript && strings.HasPrefix(res.Err.Message, "Error: function not found") {
				res.Err.Kind = ErrKindMissing
			}
			return
		}
	}
	finish(nil)
	return
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func classify(err error, denied *RunError) *RunError {
	if err == nil {
		return nil
	}
	msg := err.Error()
	switch {
	case denied != nil:
		return denied
	case strings.Contains(msg, "interrupted") || errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "context deadline"):
		return &RunError{Kind: ErrKindTimeout, Message: "the script ran out of time"}
	case strings.Contains(msg, "out of memory"):
		return &RunError{Kind: ErrKindMemory, Message: "the script used too much memory"}
	}
	return &RunError{Kind: ErrKindScript, Message: strings.TrimSpace(msg)}
}
