package crawler

import (
	"github.com/winezer0/basecrawler/fetcher"
	"github.com/winezer0/basecrawler/internal/routeexec"
	"strings"
	"time"
)

// Partition by observed document so another document's credentials or response
// cannot satisfy this entry's pending read. All requests still use the scheduler.
func responsePartition(t task) string {
	if t.documentURL != nil {
		return t.documentURL.String() + "\n"
	}
	return "\n"
}

func (c *Crawler) rememberRuntimeResponse(res *fetcher.Response, t task) {
	if !c.opts.RouteExec || res == nil || res.Truncated || res.StatusCode < 200 || res.StatusCode > 599 || t.method != "" && t.method != "GET" {
		return
	}
	headers := map[string]string{}
	for k, v := range t.headers {
		headers[k] = v
	}
	key := responsePartition(t) + routeexec.ResponseKey("GET", t.url.String(), headers)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.runtimeResponses == nil {
		c.runtimeResponses = map[string]routeexec.HTTPResponse{}
	}
	if _, exists := c.runtimeResponses[key]; exists {
		return
	}
	size := len(res.Body) + len(key)
	for k, values := range res.Header {
		size += len(k)
		for _, v := range values {
			size += len(v)
		}
	}
	if len(c.runtimeResponses) >= 512 || c.runtimeResponseBytes+size > 32<<20 {
		c.noteCompletion("runtime_response_cache_limit", 1)
		return
	}
	responseHeaders := map[string]string{}
	for k := range res.Header {
		responseHeaders[k] = res.Header.Get(k)
	}
	c.runtimeResponses[key] = routeexec.HTTPResponse{URL: res.URL.String(), Status: res.StatusCode, Headers: responseHeaders, Body: append([]byte(nil), res.Body...)}
	c.runtimeResponseBytes += size
	c.moduleRevision++
	if c.runtimeResponseRevision == nil {
		c.runtimeResponseRevision = map[string]uint64{}
	}
	c.runtimeResponseRevision[key] = c.moduleRevision
	if lifetime := c.publicResponseLifetime(res, t); lifetime > 0 {
		if c.runtimeResponsePublicUntil == nil {
			c.runtimeResponsePublicUntil = map[string]time.Time{}
		}
		c.runtimeResponsePublicUntil[key] = time.Now().Add(lifetime)
	}
}

// Caller holds c.mu while constructing an immutable execution snapshot.
func (c *Crawler) attachRuntimeResponses(source string, options *routeexec.ExecOptions) {
	partition := responsePartition(c.moduleTasks[source])
	options.HTTPResponses = map[string]routeexec.HTTPResponse{}
	for key, response := range c.runtimeResponses {
		if len(key) >= len(partition) && key[:len(partition)] == partition {
			options.HTTPResponses[key[len(partition):]] = response
		}
	}
	for key, expires := range c.runtimeResponsePublicUntil {
		if expires.After(time.Now()) {
			_, input, ok := strings.Cut(key, "\n")
			if _, owned := options.HTTPResponses[input]; ok && !owned {
				options.HTTPResponses[input] = c.runtimeResponses[key]
			}
		}
	}
	if c.runtimeResponseWaiting == nil {
		c.runtimeResponseWaiting = map[string]map[string]bool{}
	}
	c.runtimeResponseWaiting[source] = map[string]bool{}
	options.OnResponseDependency = func(key string) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.runtimeResponseWaiting[source][partition+key] = true
	}
}
