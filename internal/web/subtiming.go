package web

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Server-Timing for the reads inside the dashboard's parts, so a slow one is named in the browser's own tools and in a
// proof, not guessed at (the dashboard took 3 to 20 seconds and nothing said which read it was).

type subTimes struct {
	mu sync.Mutex
	d  map[string]time.Duration
}

type subTimesKey struct{}

func withSubTimes(ctx context.Context) (context.Context, *subTimes) {
	st := &subTimes{d: map[string]time.Duration{}}
	return context.WithValue(ctx, subTimesKey{}, st), st
}

// timeRead runs f and, when the request is collecting, records how long it took under name.
func timeRead(ctx context.Context, name string, f func()) {
	st, _ := ctx.Value(subTimesKey{}).(*subTimes)
	if st == nil {
		f()
		return
	}
	t0 := time.Now()
	f()
	st.mu.Lock()
	st.d[name] += time.Since(t0)
	st.mu.Unlock()
}

func (st *subTimes) header() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	names := make([]string, 0, len(st.d))
	for n := range st.d {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	for i, n := range names {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "%s;dur=%d", n, st.d[n].Milliseconds())
	}
	return b.String()
}
