package crawler

import (
	"maps"
	"net/url"
	"path"
	"strings"

	"github.com/winezer0/basecrawler/base"
)

const iconResourceKind = "icon"

// hasCSSSuffix reports whether the URL path ends in .css. Query strings and fragments
// do not affect the suffix decision.
func hasCSSSuffix(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return strings.EqualFold(path.Ext(u.Path), ".css")
}

func resourceRequest(r base.Request) bool {
	if r.Method != "" && r.Method != "GET" || r.Confidence != "" && r.Confidence != "certain" {
		return false
	}
	if r.Kind == iconResourceKind {
		return true
	}
	if mediaResourceRequest(r) {
		return true
	}
	// Bundler dependency tables can expose concrete module files without a
	// syntactic import call. Keep them in the resource lane, unlike bare event
	// names or symbol strings. Templates remain excluded by the guard above.
	path := strings.ToLower(strings.Split(strings.Split(r.Raw, "?")[0], "#")[0])
	if strings.HasPrefix(r.Source, "js-ast:") && (strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".mjs") || strings.HasSuffix(path, ".cjs")) {
		return true
	}
	return r.Kind == "resource" || r.Kind == "chunk" || r.Source == "script" && r.Attribute == "src" || r.Source == "sourcemap" || strings.HasPrefix(r.Source, "chunk:") || r.Source == "svelte:manifest-script" || r.Source == "css" && strings.HasSuffix(strings.ToLower(strings.Split(r.Raw, "?")[0]), ".css")
}

func resourceTask(t task) bool {
	return resourceRequest(base.Request{Raw: t.url.String(), Method: t.method, Kind: t.kind, Source: t.source, Attribute: t.attribute})
}

// resourceDepthIncrement counts fetched resource layers while treating Vite's
// observed /@id/ module aliases as transparent graph edges. They still pass
// through the normal scheduler, request/body budgets, and module cache; only
// the alias wrapper itself does not consume an additional resource-depth slot.
func resourceDepthIncrement(r base.Request) int {
	if !resourceRequest(r) {
		return 0
	}
	u, err := url.Parse(r.Raw)
	if err == nil && strings.Contains(strings.ToLower(u.Path), "/@id/") &&
		(r.Kind == "chunk" || strings.HasPrefix(r.Source, "js-ast:") || strings.HasPrefix(r.Source, "js-exec:")) {
		return 0
	}
	return 1
}

func mediaResourceTask(t task) bool {
	return mediaResourceRequest(base.Request{Method: t.method, Source: t.source, Attribute: t.attribute})
}

func mediaResourceRequest(r base.Request) bool {
	switch strings.ToLower(r.Source) {
	case "img", "source", "video", "audio", "track":
		// Image proxy URLs may not have a file extension, so classify by their
		// discovery provenance instead of the URL path.
		return true
	}
	switch strings.ToLower(r.Attribute) {
	case "background", "poster":
		return true
	}
	return false
}

// resourceRequestHeaders selects the browser resource default without changing
// explicit request contracts or caller configuration. The clone belongs to
// this dispatched task, so cached response identities include the actual Accept.
func (c *Crawler) resourceRequestHeaders(t task) map[string]string {
	if !resourceTask(t) && !isSourceMapFetch(t) {
		return t.headers
	}
	for key := range t.headers {
		if strings.EqualFold(key, "Accept") {
			return t.headers
		}
	}
	for key := range c.opts.Headers {
		if strings.EqualFold(key, "Accept") {
			return t.headers
		}
	}
	headers := maps.Clone(t.headers)
	if headers == nil {
		headers = make(map[string]string, 1)
	}
	headers["Accept"] = "*/*"
	return headers
}
