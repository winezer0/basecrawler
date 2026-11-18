package crawler

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"

	"github.com/winezer0/basecrawler/base"
)

// recordDiscovery runs independently of frontier admission and fetch limits.
// Its bound is separate from the navigation seen set; overflow is explicit.
func (c *Crawler) recordDiscovery(r base.Request, baseURL *url.URL, depth int, parent string) {
	if c.opts.OnDiscovery == nil {
		return
	}
	u, ok := c.frontier.Resolve(r.Raw, baseURL)
	if !ok {
		return
	}
	// Navigation strips fragments; evidence keeps hash-route identities.
	if raw, err := url.Parse(r.Raw); err == nil {
		u.Fragment, u.RawFragment = raw.Fragment, raw.RawFragment
	}
	result := Result{URL: u.String(), Method: r.Method, Source: r.Source, Referer: parent,
		Depth: depth, Kind: r.Kind, Confidence: r.Confidence, Tag: r.Tag, Attribute: r.Attribute,
		Params: r.Params, JSONBodyParams: r.JSONBodyParams, ParamValues: r.ParamValues}
	result.Headers = r.Headers
	params := append([]string(nil), r.Params...)
	sort.Strings(params)
	body := append([]string(nil), r.JSONBodyParams...)
	sort.Strings(body)
	key, _ := json.Marshal([]any{result.URL, r.Method, r.Source, parent, r.Kind, r.Tag, r.Attribute, params, body, r.ParamValues})
	c.emitMu.Lock()
	defer c.emitMu.Unlock()
	if c.discoveries == nil {
		c.discoveries = make(map[string]struct{})
	}
	if _, exists := c.discoveries[string(key)]; exists {
		return
	}
	if c.opts.MaxSeen > 0 && len(c.discoveries) >= c.opts.MaxSeen {
		c.noteCompletion("source_edge_limit", 1)
		if !c.discoveryDropped && c.opts.OnError != nil {
			c.opts.OnError("discovery", fmt.Errorf("source edge limit %d reached; evidence is incomplete", c.opts.MaxSeen))
		}
		c.discoveryDropped = true
		return
	}
	c.discoveries[string(key)] = struct{}{}
	c.opts.OnDiscovery(result)
}
