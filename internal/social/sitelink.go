package social

import (
	"errors"
	"regexp"
	"strings"
)

// ErrNoSiteLink is the refusal for a post that links none of our four sites. Every post carries a link to the matching page on
// embernet.ai, fireballindustries.com, hotloop.io or stablewerx.com (Eric, Marketing 2026-12-30), so an image-only or text-only
// post is refused when it is composed and again when it is scheduled or sent.
var ErrNoSiteLink = errors.New("social: every post links a page on embernet.ai, fireballindustries.com, hotloop.io or stablewerx.com, so add the link to the page this post is about")

// siteLink finds one of our four domains as a link: with or without the scheme and www, never as a subdomain of something else
// or part of an email address, and followed by a path, a query, a port, the end or a break.
var siteLink = regexp.MustCompile(`(?i)(?:^|[^a-z0-9.@_/-])(?:https?://)?(?:www\.)?(?:embernet\.ai|fireballindustries\.com|hotloop\.io|stablewerx\.com)(?:[/?#:]|$|[^a-z0-9.-]|\.(?:[^a-z0-9]|$))`)

// HasSiteLink reports whether the words link a page on one of our four sites.
func HasSiteLink(content string) bool { return siteLink.MatchString(content) }

// RequireSiteLink is nil when the words carry a link to one of our four sites, and ErrNoSiteLink when they do not.
func RequireSiteLink(content string) error {
	if HasSiteLink(content) {
		return nil
	}
	return ErrNoSiteLink
}

// SitePage is a page a post can link, with the words that make it the matching one.
type SitePage struct {
	Site  string   `json:"site"`
	Title string   `json:"title"`
	URL   string   `json:"url"`
	Words []string `json:"-"`
}

// SitePages are the pages the composer offers, each one live (read 200 from its site on 2026-12-30).
func SitePages() []SitePage {
	return []SitePage{
		{"embernet.ai", "EmberNet pricing", "https://embernet.ai/pricing.html", []string{"price", "pricing", "pilot", "plan"}},
		{"embernet.ai", "EmberRTOS", "https://embernet.ai/emberrtos.html", []string{"rtos", "real-time", "real time", "jitter"}},
		{"embernet.ai", "EmberCORE", "https://embernet.ai/embercore.html", []string{"embercore", "console", "dashboard"}},
		{"embernet.ai", "Hearth", "https://embernet.ai/hearth.html", []string{"hearth"}},
		{"embernet.ai", "EmberOps", "https://embernet.ai/emberops.html", []string{"emberops"}},
		{"embernet.ai", "EmberNet App Store", "https://embernet.ai/app-store.html", []string{"store", "app store"}},
		{"embernet.ai", "EmberNet data center edition", "https://embernet.ai/data-center-edition.html", []string{"data center", "datacenter", "co-run"}},
		{"embernet.ai", "EmberNet and CODESYS", "https://embernet.ai/codesys.html", []string{"codesys"}},
		{"embernet.ai", "Flux", "https://embernet.ai/emberflux.html", []string{"flux", "post-quantum", "encryption"}},
		{"embernet.ai", "EmberNet", "https://embernet.ai/", []string{"embernet"}},
		{"hotloop.io", "HotLoop Cascade", "https://hotloop.io/cascade/", []string{"cascade"}},
		{"hotloop.io", "HotLoop Flow", "https://hotloop.io/flow/", []string{"flow"}},
		{"hotloop.io", "HotLoop Glass", "https://hotloop.io/glass/", []string{"glass", "hmi", "screen"}},
		{"hotloop.io", "HotLoop for CODESYS", "https://hotloop.io/codesys/", []string{"codesys"}},
		{"hotloop.io", "Set up a free HotLoop demo", "https://hotloop.io/free-demo/", []string{"demo"}},
		{"hotloop.io", "HotLoop", "https://hotloop.io/", []string{"hotloop"}},
		{"fireballindustries.com", "Fireball Industries blog", "https://fireballindustries.com/blog/", []string{"blog", "post"}},
		{"fireballindustries.com", "Fireball Industries", "https://fireballindustries.com/", []string{"fireball"}},
		{"stablewerx.com", "Stable Works", "https://stablewerx.com/", []string{"stable"}},
	}
}

// SuggestPages orders the pages with the best match for the words first, so the composer offers the matching page on top. With no
// match the order is the list's own.
func SuggestPages(content string) []SitePage {
	pages := SitePages()
	low := strings.ToLower(content)
	var hit, rest []SitePage
	for _, p := range pages {
		matched := false
		for _, w := range p.Words {
			if strings.Contains(low, w) {
				matched = true
				break
			}
		}
		if matched {
			hit = append(hit, p)
		} else {
			rest = append(rest, p)
		}
	}
	return append(hit, rest...)
}
