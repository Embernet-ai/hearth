package pubsearch

import (
	"context"
	"time"
)

// lockKey is the Postgres advisory lock one replica holds while it crawls, so two replicas never read the sites at once.
const lockKey int64 = 0x7075625f7365 // "pub_se"

// Run refreshes the index at once, then every `every` (only pages whose lastmod moved), everything once per `fullEvery`, and whenever
// something sends on nudge (a site deploy). It returns when ctx ends.
func (c *Crawler) Run(ctx context.Context, nudge <-chan struct{}, every, fullEvery time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	lastFull := time.Time{}
	for {
		full := time.Since(lastFull) >= fullEvery
		if c.once(ctx, full) && full {
			lastFull = time.Now()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-nudge:
		}
	}
}

// once runs one refresh if this replica gets the lock, and says whether it ran.
func (c *Crawler) once(ctx context.Context, full bool) bool {
	conn, err := c.Store.Pool.Acquire(ctx)
	if err != nil {
		c.log().Warn("public search: no database connection", "error", err)
		return false
	}
	defer conn.Release()
	var got bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, lockKey).Scan(&got); err != nil || !got {
		return false
	}
	defer func() { _, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, lockKey) }()
	res, err := c.Refresh(ctx, full)
	if err != nil {
		c.log().Warn("public search: refresh failed", "error", err)
		return false
	}
	c.log().Info("public search: refreshed", "full", full, "listed", res.Listed, "fetched", res.Fetched, "kept", res.Kept, "skipped", res.Skipped, "removed", res.Removed, "sitemapErrors", res.SitemapErrors)
	return res.SitemapErrors == 0
}
