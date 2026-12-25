package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/winezer0/basecrawler"
)

// similarFilter merges query-value variants only when the full result evidence
// agrees. Distinct paths are never inferred to represent the same endpoint.
// Fixed-size fingerprints avoid retaining request bodies in a second index.
type similarFilter struct {
	seen    map[[sha256.Size]byte]string
	allowed int
	dropped int
	onDrop  func(rawURL, coveredBy, reason string)
}

func newSimilarFilter() (*similarFilter, error) {
	return &similarFilter{seen: make(map[[sha256.Size]byte]string)}, nil
}

// similarURL computes a comparison key without changing the emitted URL.
// Query names, multiplicity and presence remain significant; only values merge.
func similarURL(raw string) (string, []string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", nil, err
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", nil, fmt.Errorf("expected an absolute HTTP URL")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", nil, err
	}
	names := make([]string, 0, len(query))
	for name, values := range query {
		names = append(names, name)
		query[name] = make([]string, len(values))
	}
	slices.Sort(names)
	u.RawQuery = query.Encode()
	return u.String(), names, nil
}

// AllowResult preserves response state, source context and request contracts.
// A status-zero clue cannot cover a response or a different request body.
func (f *similarFilter) AllowResult(r basecrawler.Result) bool {
	identity := r
	canonical, names, err := similarURL(r.URL)
	if err != nil {
		f.allowed++
		return true
	}
	identity.URL = canonical
	identity.Method = strings.ToUpper(r.Method)
	identity.Params = append(append([]string(nil), r.Params...), names...)
	slices.Sort(identity.Params)
	identity.Params = slices.Compact(identity.Params)
	identity.JSONBodyParams = slices.Clone(r.JSONBodyParams)
	slices.Sort(identity.JSONBodyParams)
	identity.JSONBodyParams = slices.Compact(identity.JSONBodyParams)
	if len(r.Headers) > 0 {
		identity.Headers = make(map[string]string, len(r.Headers))
		for name, value := range r.Headers {
			name = strings.ToLower(name)
			// Conflicting case aliases are ambiguous; do not discard their evidence.
			if previous, exists := identity.Headers[name]; exists && previous != value {
				f.allowed++
				return true
			}
			identity.Headers[name] = value
		}
	}
	data, err := json.Marshal(identity)
	if err != nil {
		f.allowed++
		return true
	}
	key := sha256.Sum256(data)
	if firstURL, exists := f.seen[key]; exists {
		f.dropped++
		if f.onDrop != nil {
			reason := "identical_result_contract"
			if firstURL != r.URL {
				reason = "query_value_variant"
			}
			f.onDrop(r.URL, firstURL, reason)
		}
		return false
	}
	if f.seen == nil {
		f.seen = make(map[[sha256.Size]byte]string)
	}
	f.seen[key] = r.URL
	f.allowed++
	return true
}

func (f *similarFilter) Allow(rawURL string) bool {
	return f.AllowResult(basecrawler.Result{URL: rawURL, Method: "GET"})
}

func (f *similarFilter) Close() { f.seen = nil }

func (f *similarFilter) Summary() {
	fmt.Fprintf(os.Stderr, "[fsu] kept %d / dropped %d (same path and result contract; distinct paths preserved)\n", f.allowed, f.dropped)
}
