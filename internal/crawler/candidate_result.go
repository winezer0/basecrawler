package crawler

import (
	"crypto/sha256"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/crawlpolicy"
)

// candidateResult preserves the request contract without claiming a response.
func candidateResult(r base.Request, u *url.URL, depth int, parent, confidence string) Result {
	result := Result{
		URL: u.String(), Method: r.Method, Source: r.Source, Referer: parent,
		Depth: depth, Kind: r.Kind, Confidence: confidence, Evidence: r.Evidence,
		Conditional: r.Conditional, Tag: r.Tag, Attribute: r.Attribute,
		Params: slices.Clone(r.Params), JSONBodyParams: slices.Clone(r.JSONBodyParams),
		ParamValues: slices.Clone(r.ParamValues), Headers: maps.Clone(r.Headers),
	}
	for i := range result.ParamValues {
		result.ParamValues[i].Values = slices.Clone(result.ParamValues[i].Values)
	}
	if r.RequestBody != nil {
		body := *r.RequestBody
		result.RequestBody = &body
	}
	if r.StaticRequestBody != nil {
		body := *r.StaticRequestBody
		result.StaticRequestBody = &body
	}
	return result
}

// sourceEdgeIdentity is shared by discovery storage and candidate-result dedup.
// Depth is traversal metadata; the source, parent and full request distinguish edges.
func sourceEdgeIdentity(r Result) [sha256.Size]byte {
	params, body := slices.Clone(r.Params), slices.Clone(r.JSONBodyParams)
	slices.Sort(params)
	slices.Sort(body)
	data, _ := json.Marshal([]any{r.URL, r.Method, r.Source, r.Referer, r.Kind, r.Tag,
		r.Attribute, r.Evidence, params, body, r.ParamValues, r.Headers, r.RequestBody, r.StaticRequestBody,
		r.Confidence, r.Conditional})
	return sha256.Sum256(data)
}

func completeCandidateText(raw string) bool {
	if !completeRequestTarget(raw) {
		return false
	}
	for i := 0; i < 3; i++ {
		if strings.ContainsAny(raw, "{}*<>\\\x00\r\n") || strings.Contains(raw, "EXPR") ||
			strings.Contains(raw, "undefined") || raw == "null" {
			return false
		}
		decoded, err := url.PathUnescape(raw)
		if err != nil {
			return false
		}
		if decoded == raw {
			return true
		}
		raw = decoded
	}
	return false
}

// completeRequestTarget is shared by ordinary request admission and optional
// probing. Inspect components separately: an encoded JSON query is a concrete
// value, whereas a path segment such as {id} is still an unresolved template.
func completeRequestTarget(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	for _, part := range []string{u.Host, u.EscapedPath(), u.Fragment} {
		if !completeTargetPart(part, false) {
			return false
		}
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return false
	}
	for name, values := range query {
		if !completeTargetPart(name, false) {
			return false
		}
		for _, value := range values {
			if !completeTargetPart(value, true) {
				return false
			}
		}
	}
	return true
}

func completeTargetPart(part string, jsonValue bool) bool {
	for i := 0; i < 3; i++ {
		if jsonValue && json.Valid([]byte(part)) {
			return true
		}
		if strings.ContainsAny(part, "{}\x00\r\n") {
			return false
		}
		for _, segment := range strings.Split(part, "/") {
			if segment == "EXPR" || segment == "undefined" {
				return false
			}
		}
		decoded, err := url.PathUnescape(part)
		if err != nil || decoded == part {
			// A decoded percent sign can be a literal query value, not another
			// escape. The original URL/query syntax was checked by net/url.
			return true
		}
		part = decoded
	}
	return false
}

func (c *Crawler) reportConcreteCandidate(r base.Request, baseURL *url.URL, depth int, parent string) {
	if r.Confidence == "template" || r.Confidence == "clue" || r.Conditional ||
		r.Method != "" && r.Method != "GET" || isRouteTemplateCandidate(r.Raw, r.Kind, r.Source, r.Evidence) {
		return
	}
	// An explicit module import is resource evidence even when its suffix
	// resembles source code. Reporting it does not authorize a request.
	if c.opts.NoiseFilter && strings.HasPrefix(r.Source, "js-ast:") && crawlpolicy.NoisyJSPath(r.Raw) && !(r.Kind == "chunk" && r.Evidence == "module-load") {
		return
	}
	qualified := (r.Evidence == "request-call" || r.Evidence == "navigation-call") && r.Method == "GET" || r.Kind == "route" || resourceRequest(r)
	switch r.Source {
	case "json":
		u, err := url.Parse(r.Raw)
		qualified = err == nil && r.Method == "GET" && u.User == nil && u.Opaque == "" &&
			completeCandidateText(r.Raw) && !crawlpolicy.HasRouteParam(u.Path)
	case "a", "area", "iframe", "frame", "script", "link", "form", "meta", "redirect", "json-pagination", "sitemap", "llms.txt":
		qualified = true
	}
	qualified = qualified || strings.HasPrefix(r.Source, "header:")
	if !qualified {
		return
	}
	if u, ok := c.frontier.Resolve(r.Raw, baseURL); ok {
		c.emit(candidateResult(r, u, depth, parent, "clue"))
	}
}

// allowCandidateResult runs under emitMu. Only bounded fingerprints are stored;
// a candidate can never suppress a later response or failure.
func (c *Crawler) allowCandidateResult(r Result) bool {
	if r.StatusCode != 0 || r.Error != "" {
		return true
	}
	key := sourceEdgeIdentity(r)
	if _, exists := c.reportedCandidates[key]; exists {
		return false
	}
	if c.opts.MaxSeen > 0 && len(c.reportedCandidates) >= c.opts.MaxSeen {
		c.noteCompletion("candidate_result_limit", 1)
		return false
	}
	if c.reportedCandidates == nil {
		c.reportedCandidates = make(map[[sha256.Size]byte]struct{})
	}
	c.reportedCandidates[key] = struct{}{}
	return true
}
