package web

import (
	"net/http"
	"strings"
)

// CollapseLeadingSlashes sends a request whose path starts with two or more slashes ("//", "//tasks") to the same
// path with one, keeping the query. A browser reads "//" as an address with no host, so the page could not even ask
// for its data. It sits outside sign-in so a signed-out visitor is sent to one clean address too.
func CollapseLeadingSlashes(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "//") {
			to := "/" + strings.TrimLeft(r.URL.Path, "/")
			if r.URL.RawQuery != "" {
				to += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, to, http.StatusPermanentRedirect)
			return
		}
		next.ServeHTTP(w, r)
	})
}
