package pubsearch

import "net/url"

// Site is one public host we index: its key for the site chips, the name a person reads, and the sitemap the crawl starts from.
// Base, when set, is the in-cluster address pages are fetched from (the public host goes in the Host header), so a crawl never
// leaves the cluster.
type Site struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Host    string `json:"host"`
	Sitemap string `json:"sitemap"`
	Base    string `json:"base,omitempty"`
	// PublicPaths are path prefixes on this host served by another app than the site's own pod (the blog on fireballindustries.com), so
	// they are read at the public address even when Base is set.
	PublicPaths []string `json:"publicPaths,omitempty"`
}

// DefaultSites is the whole public estate and nothing else (memory internal-apps-never-indexed). A URL on any other host is never kept.
func DefaultSites() []Site {
	return []Site{
		{Key: "embernet", Name: "EmberNet", Host: "embernet.ai", Sitemap: "https://embernet.ai/sitemap.xml"},
		{Key: "fireball", Name: "Fireball Industries", Host: "fireballindustries.com", Sitemap: "https://fireballindustries.com/sitemap.xml", PublicPaths: []string{"/blog"}},
		{Key: "hotloop", Name: "HotLoop", Host: "hotloop.io", Sitemap: "https://hotloop.io/sitemap.xml"},
		{Key: "hotloop", Name: "HotLoop", Host: "hotloop.io", Sitemap: "https://hotloop.io/docs/sitemap-index.xml"},
		{Key: "stableworks", Name: "Stable Works", Host: "stablewerx.com", Sitemap: "https://stablewerx.com/sitemap.xml"},
		{Key: "store", Name: "EmberNet Store", Host: "store.embernet.ai", Sitemap: "https://store.embernet.ai/sitemap.xml"},
	}
}

// SiteFor names which site a page URL belongs to: the blog and the docs are their own chips on their host.
func SiteFor(sites []Site, raw string) (key, name string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return "", "", false
	}
	for _, s := range sites {
		if u.Host != s.Host {
			continue
		}
		switch {
		case s.Host == "fireballindustries.com" && hasPrefix(u.Path, "/blog"):
			return "blog", "Fireball Blog", true
		case s.Host == "embernet.ai" && hasPrefix(u.Path, "/docs"):
			return "embernet-docs", "EmberNet Docs", true
		case s.Host == "hotloop.io" && hasPrefix(u.Path, "/docs"):
			return "hotloop-docs", "HotLoop Docs", true
		}
		return s.Key, s.Name, true
	}
	return "", "", false
}

func hasPrefix(p, prefix string) bool {
	return p == prefix || len(p) > len(prefix) && p[:len(prefix)+1] == prefix+"/"
}
