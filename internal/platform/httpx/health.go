package httpx

import (
	"encoding/json"
	"net/http"

	"github.com/Embernet-ai/hearth/internal/platform/buildinfo"
)

// Check is one dependency's health. Name is stable; the acceptance test and the
// Kubernetes probes both key on it.
type Check struct {
	Name string
	// Probe returns nil when the dependency is usable. It must be cheap and it
	// must have its own timeout, because a readiness probe that hangs is worse
	// than one that fails.
	Probe func(r *http.Request) error
	// Optional marks a dependency the app can run without, one whose loss costs a feature and not the whole app (the object store: files
	// stop, sign-in, tasks, chat and the calendar go on). A failing optional check never fails /readyz, so Kubernetes keeps sending traffic
	// to the pod; it is still reported by name in both responses and fails /readyz/full, which is what an alert watches, so an outage is never hidden.
	Optional bool
	// Quick is what /readyz asks of an Optional dependency instead of Probe: an answer from state the process already holds, with no network call and no
	// wait. Kubernetes gives a readiness probe one second, and a live probe of a slow dependency can take longer, so asking it there would fail
	// the whole app's readiness for the very dependency Optional says the app can run without (hearth.fireballz.ai, 2026-12-31, 2.56.109 on a node whose
	// path to the file store was slow). /readyz/full still runs Probe, live.
	Quick func() error
}

type healthResponse struct {
	Status string            `json:"status"`
	Build  buildinfo.Info    `json:"build"`
	Checks map[string]string `json:"checks,omitempty"`
	// Degraded names the optional dependencies that are down. Empty when everything answers.
	Degraded []string `json:"degraded,omitempty"`
}

// Health serves liveness and readiness.
//
// Liveness answers "is this process wedged", so it must not touch dependencies:
// a Postgres blip should never cause Kubernetes to kill an otherwise fine pod.
// Readiness answers "should traffic come here", so it runs the checks.
func Health(checks ...Check) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, healthResponse{
			Status: "ok",
			Build:  buildinfo.Get(),
		})
	})

	// run asks every check. required is whether a required one failed; degraded lists the optional ones that did.
	run := func(r *http.Request, live bool) (results map[string]string, required bool, degraded []string) {
		results = make(map[string]string, len(checks))
		for _, c := range checks {
			probe := c.Probe
			if !live && c.Optional && c.Quick != nil {
				quick := c.Quick
				probe = func(*http.Request) error { return quick() }
			}
			if err := probe(r); err != nil {
				results[c.Name] = err.Error()
				if c.Optional {
					degraded = append(degraded, c.Name)
				} else {
					required = true
				}
				continue
			}
			results[c.Name] = "ok"
		}
		return results, required, degraded
	}
	answer := func(w http.ResponseWriter, results map[string]string, code int, degraded []string) {
		status := "ok"
		if code != http.StatusOK {
			status = "degraded"
		}
		writeJSON(w, code, healthResponse{Status: status, Build: buildinfo.Get(), Checks: results, Degraded: degraded})
	}

	// Readiness: only what the app cannot run without. Optional dependencies are reported and never fail it.
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		results, required, degraded := run(r, false)
		code := http.StatusOK
		if required {
			code = http.StatusServiceUnavailable
		}
		answer(w, results, code, degraded)
	})

	// Full health: fails when anything is down, optional dependencies included. Not a probe of Kubernetes: the alert reads this one.
	mux.HandleFunc("GET /readyz/full", func(w http.ResponseWriter, r *http.Request) {
		results, required, degraded := run(r, true)
		code := http.StatusOK
		if required || len(degraded) > 0 {
			code = http.StatusServiceUnavailable
		}
		answer(w, results, code, degraded)
	})

	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
