package pubsearch

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Embernet-ai/hearth/internal/usearch"
)

// Finder is the staff unified search's Public sites source: the same index the public search box reads.
type Finder struct {
	store *Store
	sites []Site
}

// NewFinder reads public_pages through pool.
func NewFinder(pool *pgxpool.Pool, sites []Site) *Finder {
	return &Finder{store: &Store{Pool: pool}, sites: sites}
}

// Public implements usearch.PublicFinder.
func (f *Finder) Public(ctx context.Context, q string, limit int) ([]usearch.EntryHit, error) {
	hits, _, err := f.store.Search(ctx, f.sites, q, SearchOpts{Limit: limit, Terms: usearch.Terms(q)})
	if err != nil {
		return nil, err
	}
	out := make([]usearch.EntryHit, 0, len(hits))
	for _, h := range hits {
		out = append(out, usearch.EntryHit{ID: h.URL, Title: h.Title, Detail: h.Snippet, Href: h.URL, Place: h.SiteName, At: h.Lastmod})
	}
	return out, nil
}
