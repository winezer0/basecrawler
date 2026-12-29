package crawler

import (
	"net/url"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/fetcher"
	parse2 "github.com/winezer0/basecrawler/parse"
)

func (c *Crawler) captureAPIContext(reqs []base.Request, res *fetcher.Response, depth int) []base.Request {
	if strings.HasSuffix(res.URL.Path, ".js") {
		if b := parse2.CompiledAPIBase(string(res.Body)); b != "" {
			c.mu.Lock()
			if c.apiContexts == nil {
				c.apiContexts = make(map[string]string)
			}
			c.apiContexts[res.URL.String()] = b
			c.mu.Unlock()
		}
	}
	if !parse2.LooksLikeSourceMap(res.URL.Path, res.Body) || !parse2.SourceMapUsesAPIEnvironment(res.Body) || !strings.HasSuffix(res.URL.Path, ".js.map") {
		return reqs
	}
	if c.opts.MaxDepth > 0 && depth > c.opts.MaxDepth {
		return reqs
	}
	generated := *res.URL
	generated.Path = strings.TrimSuffix(generated.Path, ".map")
	generated.RawPath = ""
	filtered := make([]base.Request, 0, len(reqs)+1)
	for _, r := range reqs {
		if r.Confidence == "clue" || r.Source != "sourcemap:content" || !strings.HasPrefix(r.Raw, "/api/") {
			filtered = append(filtered, r)
			continue
		}
		u, ok := c.frontier.Resolve(r.Raw, res.URL)
		if !ok {
			continue
		}
		pending := Result{URL: u.String(), Method: r.Method, Source: r.Source, Attribute: r.Attribute, Tag: r.Tag,
			Referer: res.URL.String(), Depth: depth, Params: r.Params, JSONBodyParams: r.JSONBodyParams,
			ParamValues: r.ParamValues, Confidence: r.Confidence, APIBaseEvidence: generated.String(), Headers: r.Headers, StaticRequestBody: r.StaticRequestBody}
		c.mu.Lock()
		c.apiPending = append(c.apiPending, pending)
		c.mu.Unlock()
		// Until the compiled context has been fetched, this is an unresolved clue,
		// not a request to the frontend host. Preserve the path and module evidence.
		pending.Confidence = "clue"
		c.emit(pending)
		r.Confidence = "clue"
		c.recordDiscovery(r, res.URL, depth, res.URL.String())
	}
	// Context fetch is regular navigation: same scope, depth and request budget.
	filtered = append([]base.Request{{Raw: generated.String(), Method: "GET", Source: "sourcemap:generated"}}, filtered...)
	return filtered
}

func (c *Crawler) resolvePendingAPIs() {
	for _, r := range c.apiPending {
		b := c.apiContexts[r.APIBaseEvidence]
		if b == "" {
			continue
		}
		original, _ := url.Parse(r.URL)
		target, ok := c.frontier.Resolve(strings.TrimRight(b, "/")+"/"+strings.TrimLeft(original.EscapedPath(), "/")+querySuffix(original.RawQuery), nil)
		if !ok {
			continue
		}
		r.OriginalURL, r.URL, r.APIBaseURL = r.URL, target.String(), b
		if r.Confidence == "" {
			r.Confidence = "interface"
		}
		c.emit(r)
		c.recordDiscovery(base.Request{Raw: r.URL, Method: r.Method, Source: "sourcemap:client-base", Tag: r.Tag, Confidence: r.Confidence, Params: r.Params, JSONBodyParams: r.JSONBodyParams, Headers: r.Headers, StaticRequestBody: r.StaticRequestBody}, nil, r.Depth, r.APIBaseEvidence)
	}
}

func querySuffix(query string) string {
	if query != "" {
		return "?" + query
	}
	return ""
}
