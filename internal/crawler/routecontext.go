package crawler

import (
	"github.com/winezer0/basecrawler/base"
	"net/url"
	"strings"
)

// expandDataContext binds a single data-path placeholder to an observed page
// segment sharing its preceding literal anchor. This remains an inferred
// candidate; normal navigation supplies HTTP evidence, scope and budget checks.
func (c *Crawler) expandDataContext(reqs []base.Request, resource *url.URL, referer string) []base.Request {
	if !c.opts.RouteExpand {
		return reqs
	}
	contexts := append([]*url.URL(nil), c.routeContexts...)
	if u, err := url.Parse(referer); err == nil && u.Host == resource.Host {
		contexts = append(contexts, u)
	}
	var added []base.Request
	for _, r := range reqs {
		if r.Confidence != "template" || (r.Method != "" && r.Method != "GET") {
			continue
		}
		u, err := url.Parse(r.Raw)
		if err != nil {
			continue
		}
		u = resource.ResolveReference(u)
		if u.Host != resource.Host || !strings.HasSuffix(u.Path, ".json") || u.RawQuery != "" || strings.Count(u.Path, "EXPR") != 1 {
			continue
		}
		parts := strings.Split(u.Path, "/")
		slot := -1
		for i, s := range parts {
			if s == "EXPR" {
				slot = i
			}
		}
		if slot < 2 || parts[slot-1] == "" {
			continue
		}
		values := map[string]bool{}
		for _, page := range contexts {
			if page.Host != resource.Host {
				continue
			}
			p := strings.Split(page.Path, "/")
			for i := 1; i+1 < len(p); i++ {
				if p[i] == parts[slot-1] && p[i+1] != "" && !strings.ContainsAny(p[i+1], ".{}:") {
					values[p[i+1]] = true
				}
			}
		}
		if len(values) != 1 {
			continue
		}
		for value := range values {
			parts[slot] = value
		}
		if !c.reserveRouteExpand() {
			break
		}
		u.Path = strings.Join(parts, "/")
		u.RawPath = ""
		candidate := r
		candidate.Raw = u.String()
		candidate.Source = "js:route-context"
		candidate.Confidence = ""
		added = append(added, candidate)
	}
	return append(reqs, added...)
}
