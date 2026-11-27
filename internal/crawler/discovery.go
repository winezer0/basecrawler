package crawler

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"sort"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/crawlpolicy"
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
	confidence := r.Confidence
	if strings.HasPrefix(r.Source, "js-ast:") && r.Evidence == "literal" && crawlpolicy.SourceModulePath(r.Raw) {
		confidence = "clue"
	}
	result := Result{URL: u.String(), Method: r.Method, Source: r.Source, Referer: parent,
		Depth: depth, Kind: r.Kind, Confidence: confidence, Evidence: r.Evidence, Conditional: r.Conditional, Tag: r.Tag, Attribute: r.Attribute,
		Params: r.Params, JSONBodyParams: r.JSONBodyParams, ParamValues: r.ParamValues}
	result.Headers = maps.Clone(r.Headers)
	result.RequestBody = r.RequestBody
	params := append([]string(nil), r.Params...)
	sort.Strings(params)
	body := append([]string(nil), r.JSONBodyParams...)
	sort.Strings(body)
	canonicalKey, _ := json.Marshal([]any{result.URL, r.Method, r.Source, parent, r.Kind, r.Tag, r.Attribute, r.Evidence, params, body, r.ParamValues, result.Headers, result.RequestBody, confidence, r.Conditional})
	key := sha256.Sum256(canonicalKey)
	c.emitMu.Lock()
	defer c.emitMu.Unlock()
	if c.discoveries == nil {
		c.discoveries = make(map[[32]byte]struct{})
	}
	if _, exists := c.discoveries[key]; exists {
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
	c.discoveries[key] = struct{}{}
	c.opts.OnDiscovery(result)
}

func (c *Crawler) deferSelfGeneratedPathRequest(r base.Request, baseURL *url.URL, depth int, referer string) bool {
	u, ok := c.frontier.Resolve(r.Raw, baseURL)
	if !ok {
		return false
	}
	reason := ""
	relativeEndpoint := false
	if isSelfExpandingRelativeEndpoint(r.Source, r.Evidence, u, baseURL) {
		reason = "relative_path_self_expansion"
		relativeEndpoint = true
	} else if reference, err := url.Parse(referer); err == nil &&
		isSelfURLSlashAlias(r.Source, r.Tag, r.Attribute, u, reference) {
		reason = "self_url_slash_alias"
	}
	if reason == "" {
		return false
	}
	c.recordDiscovery(r, baseURL, depth, referer)
	c.recordDeferredRequest(task{
		url: u, method: r.Method, source: r.Source, evidence: r.Evidence,
		depth: depth, referer: referer, relativeEndpoint: relativeEndpoint,
	}, reason)
	return true
}

// clueReason keeps an unresolved execution branch visible to the audit.
func clueReason(r base.Request) string {
	if r.Conditional {
		return "conditional_execution_unresolved"
	}
	return "confidence_clue"
}
