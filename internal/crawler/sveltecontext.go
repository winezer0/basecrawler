package crawler

import (
	"net/url"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/fetcher"
	parse2 "github.com/winezer0/basecrawler/parse"
)

// Capture original navigation paths before redirects discard their hydration.
// Manifest metadata supplies node contracts for those paths independently.
func (c *Crawler) captureSvelteContext(reqs []base.Request, res *fetcher.Response, original *url.URL) []base.Request {
	manifest := (*parse2.SvelteManifest)(nil)
	if strings.Contains(res.URL.Path, "/_app/") && strings.HasSuffix(res.URL.Path, ".js") {
		manifest = parse2.ParseSvelteManifest(res.Body)
	}
	svelteHTML := strings.Contains(res.ContentType, "html") && strings.Contains(string(res.Body), "__sveltekit_")
	if manifest == nil && !svelteHTML {
		return reqs
	}
	origin := res.URL.Scheme + "://" + res.URL.Host
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sveltePages == nil {
		c.sveltePages = map[string]map[string]*url.URL{}
		c.svelteManifests = map[string]*parse2.SvelteManifest{}
		c.svelteIssued = map[string]bool{}
	}
	if c.sveltePages[origin] == nil {
		c.sveltePages[origin] = map[string]*url.URL{}
	}
	add := func(u *url.URL) {
		if u != nil && u.Host == res.URL.Host && u.Scheme == res.URL.Scheme && len(c.sveltePages[origin]) < 4096 {
			c.sveltePages[origin][u.String()] = u
		}
	}
	if svelteHTML {
		add(original)
		add(res.URL)
		for i, r := range reqs {
			if strings.Contains(r.Raw, "/_app/immutable/entry/app.") && strings.HasSuffix(r.Raw, ".js") {
				reqs[i].Source = "svelte:manifest-script"
			}
			if r.Source == "a" || r.Kind == "route" {
				if u, err := url.Parse(r.Raw); err == nil {
					add(res.URL.ResolveReference(u))
				}
			}
		}
	}
	if manifest != nil {
		c.svelteManifests[origin] = manifest
	}
	if m := c.svelteManifests[origin]; m != nil {
		var pages []*url.URL
		for _, page := range c.sveltePages[origin] {
			pages = append(pages, page)
		}
		for _, r := range m.Requests(res.URL, pages) {
			if !c.svelteIssued[r.Raw] {
				c.svelteIssued[r.Raw] = true
				reqs = append(reqs, r)
			}
		}
	}
	return reqs
}
