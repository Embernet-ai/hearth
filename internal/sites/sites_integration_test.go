package sites_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/sites"
)

// A site is made with a home page, built up page by page, shown to the public only once published, and archived rather than deleted.
func TestSiteLifecycle(t *testing.T) {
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
	org, other, who := uuid.NewString(), uuid.NewString(), uuid.NewString()
	slug := "t-" + strings.ToLower(uuid.NewString()[:12])
	t.Cleanup(func() {
		_, _ = pools.Web.Exec(context.Background(), `DELETE FROM sites WHERE org_id IN ($1,$2)`, org, other)
	})
	s := sites.New(pools.Web)

	site, err := s.Create(ctx, org, who, "Plant 2", slug)
	if err != nil || len(site.Pages) != 1 || site.Pages[0].Slug != "home" || site.Published {
		t.Fatalf("create: %v %+v", err, site)
	}
	if _, err := s.Create(ctx, other, who, "Copy", slug); !errors.Is(err, sites.ErrTaken) {
		t.Fatalf("the same address twice: %v", err)
	}
	if _, err := s.Create(ctx, org, who, "Bad", "Has Spaces"); !errors.Is(err, sites.ErrBad) {
		t.Fatalf("a bad address: %v", err)
	}
	if _, err := s.Published(ctx, slug); !errors.Is(err, sites.ErrNotFound) {
		t.Fatalf("an unpublished site was public: %v", err)
	}
	if _, err := s.SavePage(ctx, org, site.ID, "about", "About", []*sites.Block{{Type: "text", Text: "We make pumps"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SavePage(ctx, org, site.ID, "about", "About us", []*sites.Block{{Type: "text", Text: "We make pumps and valves"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SavePage(ctx, org, site.ID, "bad", "Bad", []*sites.Block{{Type: "button", Label: "x", URL: "javascript:alert(1)"}}); !errors.Is(err, sites.ErrBad) {
		t.Fatalf("a javascript button was kept: %v", err)
	}
	if _, err := s.Get(ctx, other, site.ID); !errors.Is(err, sites.ErrNotFound) {
		t.Fatalf("another org read the site: %v", err)
	}
	yes := true
	if _, err := s.Update(ctx, org, site.ID, nil, &sites.Theme{Color: "#336699", Font: "serif"}, &yes); err != nil {
		t.Fatal(err)
	}
	pub, err := s.Published(ctx, slug)
	if err != nil || len(pub.Pages) != 2 || pub.Pages[1].Title != "About us" || pub.Theme.Color != "#336699" {
		t.Fatalf("published: %v %+v", err, pub)
	}
	img := uuid.NewString()
	if _, err := s.SavePage(ctx, org, site.ID, "gallery", "Gallery", []*sites.Block{{Type: "image", File: img, Alt: "a pump"}}); err != nil {
		t.Fatal(err)
	}
	if !s.UsesFile(ctx, slug, img) || s.UsesFile(ctx, slug, uuid.NewString()) {
		t.Fatal("a picture is served only to a site that shows it")
	}
	if err := s.ArchivePage(ctx, org, site.ID, "home"); !errors.Is(err, sites.ErrBad) {
		t.Fatalf("the home page was archived: %v", err)
	}
	if err := s.ArchivePage(ctx, org, site.ID, "about"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(ctx, org, site.ID); len(got.Pages) != 2 {
		t.Fatalf("an archived page leaves the site: %d", len(got.Pages))
	}
	if err := s.Archive(ctx, org, site.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Published(ctx, slug); !errors.Is(err, sites.ErrNotFound) {
		t.Fatalf("an archived site stayed public: %v", err)
	}
}
