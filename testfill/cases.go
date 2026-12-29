package testfill

import (
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/winezer0/basecrawler"
	"github.com/winezer0/basecrawler/parse"
)

const DefaultCasesPerInterface = 3

type interfaceGroup struct {
	id       string
	results  []basecrawler.Result
	requests []TestRequest
	seen     map[string]bool
}

var endpointSlot = regexp.MustCompile(`\$\{[^{}]+\}|\{[^{}]+\}|EXPR`)
var colonSlot = regexp.MustCompile(`^:[A-Za-z_][A-Za-z0-9_]*(?:\([^)]*\))?$`)

// interfaceKey retains the origin, HTTP method and source path shape. Query
// values and body fields vary within one interface. Numeric literal paths are
// preserved rather than guessed to be parameters.
func interfaceKey(method, raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return strings.ToUpper(method) + " " + raw
	}
	path := endpointSlot.ReplaceAllString(u.EscapedPath(), "{}")
	// Parse decodes escaped braces, but preserve encoded slashes in static paths.
	path = strings.NewReplacer("%7B", "{", "%7b", "{", "%7D", "}", "%7d", "}").Replace(path)
	path = endpointSlot.ReplaceAllString(path, "{}")
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		if colonSlot.MatchString(segment) {
			segments[i] = "{}"
		}
	}
	if path == "" {
		segments = []string{"", ""}
	}
	return strings.ToUpper(method) + " " + strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + strings.Join(segments, "/")
}

func generateInterfaceCases(results []basecrawler.Result, cfg Config) []TestRequest {
	limit := cfg.CasesPerInterface
	if limit == 0 {
		limit = DefaultCasesPerInterface
	}
	if limit < 1 {
		return nil
	}
	var groups []*interfaceGroup
	byID := map[string]*interfaceGroup{}
	for _, r := range results {
		method, raw := r.Method, r.URL
		if r.Kind == "curl" && r.Raw != "" {
			cmd := parse.ParseCurl(r.Raw)
			if cmd == nil {
				continue
			}
			method, raw = cmd.Method, cmd.URL
		}
		if method == "" {
			method = cfg.DefaultMethod
		}
		id := interfaceKey(method, raw)
		group := byID[id]
		if group == nil {
			group = &interfaceGroup{id: id, seen: map[string]bool{}}
			byID[id] = group
			groups = append(groups, group)
		}
		group.results = append(group.results, r)
	}
	// Explicit encoding evidence must not be starved by an earlier generic AST
	// discovery of the same endpoint. Preserve stable order within each class.
	for _, group := range groups {
		group.results = preferObservedBodies(group.results)
		group.results = preferExecutedQueries(group.results)
		sort.SliceStable(group.results, func(i, j int) bool {
			iObserved := group.results[i].Evidence == "executed-request-call" && group.results[i].RequestBody != nil
			jObserved := group.results[j].Evidence == "executed-request-call" && group.results[j].RequestBody != nil
			if iObserved != jObserved {
				return iObserved
			}
			return len(group.results[i].JSONBodyParams) > 0 && len(group.results[j].JSONBodyParams) == 0
		})
	}
	// Every interface gets its first case before any gets its second. An
	// explicit global generation or send budget therefore has predictable scope.
	var out []TestRequest
generation:
	for round := 0; round < limit; round++ {
		for _, group := range groups {
			if cfg.MaxRequests > 0 && len(out) >= cfg.MaxRequests {
				break generation
			}
			if len(group.requests) >= limit {
				continue
			}
			for _, r := range group.results {
				src := cfg.Source
				if src == nil {
					seeded := NewSeededSource(1)
					seeded.caseOffset = round
					src = seeded
				}
				var tr TestRequest
				if r.Kind == "curl" && r.Raw != "" {
					var ok bool
					tr, ok = fromCurl(r, cfg, src)
					if !ok {
						continue
					}
				} else {
					tr = fromPlain(r, cfg, src)
				}
				// A malformed template produces one traceable skip, rather than
				// several unfillable variants with different body parameters.
				var key string
				if tr.UnresolvedReason != "" {
					key = "unresolved:" + tr.UnresolvedReason
				} else {
					encoded, _ := json.Marshal([]any{tr.Method, tr.SentURL(), tr.Body, tr.Headers})
					key = string(encoded)
				}
				if group.seen[key] {
					continue
				}
				group.seen[key] = true
				tr.InterfaceID, tr.CaseLimit = group.id, limit
				tr.CaseIndex = len(group.requests) + 1
				group.requests = append(group.requests, tr)
				out = append(out, tr)
				break
			}
		}
	}
	for i := range out {
		if len(byID[out[i].InterfaceID].requests) < limit {
			if out[i].UnresolvedReason != "" {
				out[i].GenerationNote = "unresolved_template"
			} else if cfg.MaxRequests > 0 && len(out) >= cfg.MaxRequests {
				out[i].GenerationNote = "global_generation_budget"
			} else {
				out[i].GenerationNote = "insufficient_distinct_inputs"
			}
		}
	}
	return out
}
