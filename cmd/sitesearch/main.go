// Command sitesearch is the public unified search: it keeps the pages of our public sites indexed and answers the search box on
// every one of them. It is a different process from Hearth on purpose (the public read surface is not the authoring surface), built
// into the same image and released with it.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Embernet-ai/hearth/internal/platform/buildinfo"
	"github.com/Embernet-ai/hearth/internal/platform/pg"
	"github.com/Embernet-ai/hearth/internal/pubsearch"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "sitesearch: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	dsn := os.Getenv("HEARTH_DATABASE_URL")
	addr := envOr("SITESEARCH_ADDR", ":8080")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pools, err := pg.Open(ctx, pg.DefaultOptions(dsn))
	if err != nil {
		return err
	}
	defer pools.Close()

	sites := pubsearch.DefaultSites()
	// SITESEARCH_BASES is "host=http://service.namespace.svc,host=...": where each public host is read from inside the cluster.
	for _, kv := range strings.Split(os.Getenv("SITESEARCH_BASES"), ",") {
		host, base, ok := strings.Cut(strings.TrimSpace(kv), "=")
		if !ok {
			continue
		}
		for i := range sites {
			if sites[i].Host == host {
				sites[i].Base = base
			}
		}
	}
	store := &pubsearch.Store{Pool: pools.Web}
	crawler := &pubsearch.Crawler{Store: store, Sites: sites, Log: log}

	nudge := make(chan struct{}, 1)
	api := &pubsearch.API{Store: store, Sites: sites, Version: buildinfo.Get().Revision, Refresh: func() {
		select {
		case nudge <- struct{}{}:
		default:
		}
	}}
	srv := &http.Server{Addr: addr, Handler: api.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		crawler.Run(ctx, nudge, 10*time.Minute, 24*time.Hour)
	}()
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("sitesearch listening", "addr", addr, "sites", len(sites))
	select {
	case <-ctx.Done():
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	shut, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shut)
	wg.Wait()
	return nil
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
