package parse

import (
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/winezer0/basecrawler/base"
)

type SvelteManifest struct {
	routes map[string][]any
	server map[int]bool
}

// ParseSvelteManifest accepts explicit exported route and server-load tables.
// Negative leaf IDs encode a server load using the ones' complement.
func ParseSvelteManifest(src []byte) *SvelteManifest {
	if !strings.Contains(string(src), "server_loads") || !strings.Contains(string(src), "dictionary") {
		return nil
	}
	ts := literalTokens(src)
	d, ok := exportedLiteral(src, ts, "dictionary")
	if !ok {
		return nil
	}
	s, ok := exportedLiteral(src, ts, "server_loads")
	if !ok {
		return nil
	}
	dict, ok := d.(map[string]any)
	if !ok || len(dict) > 4096 {
		return nil
	}
	loads, ok := s.([]any)
	if !ok {
		return nil
	}
	m := &SvelteManifest{routes: map[string][]any{}, server: map[int]bool{}}
	for _, x := range loads {
		n, ok := x.(int)
		if !ok || n < 0 {
			return nil
		}
		m.server[n] = true
	}
	for path, value := range dict {
		r, ok := value.([]any)
		if !ok || len(r) == 0 || !strings.HasPrefix(path, "/") {
			return nil
		}
		m.routes[path] = r
	}
	return m
}

func (m *SvelteManifest) Requests(origin *url.URL, observed []*url.URL) []base.Request {
	paths := map[string]*url.URL{}
	patterns := make([]string, 0, len(m.routes))
	for route := range m.routes {
		patterns = append(patterns, route)
	}
	sort.Slice(patterns, func(i, j int) bool {
		a, b := strings.Count(patterns[i], "["), strings.Count(patterns[j], "[")
		if a != b {
			return a < b
		}
		return patterns[i] < patterns[j]
	})
	for _, page := range observed {
		if page != nil && page.Host == origin.Host && page.Scheme == origin.Scheme {
			paths[page.String()] = page
		}
	}
	// Static routes are explicit manifest evidence, not guessed paths.
	for _, route := range patterns {
		path := svelteRoutePath(route)
		if !strings.ContainsAny(path, "[]") {
			u := origin.ResolveReference(&url.URL{Path: path})
			u.RawQuery = ""
			u.Fragment = ""
			paths[u.String()] = u
		}
	}
	keys := make([]string, 0, len(paths))
	for key := range paths {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	seen := map[string]bool{}
	var out []base.Request
	for _, key := range keys {
		page := paths[key]
		for _, route := range patterns {
			if !svelteRouteMatches(svelteRoutePath(route), page.Path) {
				continue
			}
			mask, ok := m.mask(m.routes[route])
			if !ok {
				continue
			}
			masks := []string{mask}
			if len(mask) > 1 && mask[0] == '1' {
				v := "0" + mask[1:]
				if strings.Contains(v, "1") {
					masks = append(masks, v)
				}
			}
			for _, bits := range masks {
				u := *page
				u.Fragment = ""
				u.RawPath = strings.TrimSuffix(page.EscapedPath(), "/") + "/__data.json"
				u.Path, _ = url.PathUnescape(u.RawPath)
				q := u.Query()
				reserved := false
				for k := range q {
					if strings.HasPrefix(k, "x-sveltekit-") {
						reserved = true
					}
				}
				if reserved {
					continue
				}
				if strings.HasSuffix(page.EscapedPath(), "/") {
					q.Set("x-sveltekit-trailing-slash", "1")
				}
				q.Set("x-sveltekit-invalidated", bits)
				u.RawQuery = q.Encode()
				if !seen[u.String()] {
					seen[u.String()] = true
					out = append(out, base.Request{Raw: u.String(), Method: "GET", Source: "svelte-data:manifest"})
				}
			}
			break // static routes precede parameter routes in the generated table
		}
	}
	return out
}

func (m *SvelteManifest) mask(route []any) (string, bool) {
	leaf, ok := route[0].(int)
	if !ok {
		return "", false
	}
	layouts := []any{0}
	errors := []any{1}
	if len(route) > 1 && route[1] != nil {
		v, ok := route[1].([]any)
		if !ok {
			return "", false
		}
		layouts = append(layouts, v...)
	}
	if len(route) > 2 && route[2] != nil {
		v, ok := route[2].([]any)
		if !ok {
			return "", false
		}
		errors = append(errors, v...)
	}
	for len(layouts) < len(errors) {
		layouts = append(layouts, nil)
	}
	if len(layouts) > 31 {
		return "", false
	}
	var bits strings.Builder
	for _, v := range layouts {
		if v == nil {
			bits.WriteByte('0')
			continue
		}
		n, ok := v.(int)
		if !ok || n < 0 {
			return "", false
		}
		if m.server[n] {
			bits.WriteByte('1')
		} else {
			bits.WriteByte('0')
		}
	}
	if leaf < 0 {
		bits.WriteByte('1')
	} else {
		bits.WriteByte('0')
	}
	mask := bits.String()
	return mask, strings.Contains(mask, "1")
}

func svelteRoutePath(route string) string {
	var parts []string
	for _, part := range strings.Split(strings.Trim(route, "/"), "/") {
		if strings.HasPrefix(part, "(") && strings.HasSuffix(part, ")") {
			continue
		}
		parts = append(parts, part)
	}
	return "/" + strings.Join(parts, "/")
}

func svelteRouteMatches(route, path string) bool {
	var pattern strings.Builder
	pattern.WriteString("^")
	for _, part := range strings.Split(strings.Trim(route, "/"), "/") {
		if part == "" {
			continue
		}
		if strings.HasPrefix(part, "[[") && strings.HasSuffix(part, "]]") {
			pattern.WriteString("(?:/[^/]+)?")
		} else if strings.HasPrefix(part, "[...") && strings.HasSuffix(part, "]") {
			pattern.WriteString("(?:/.*)?")
		} else if strings.HasPrefix(part, "[") && strings.HasSuffix(part, "]") {
			pattern.WriteString("/[^/]+")
		} else {
			pattern.WriteString("/" + regexp.QuoteMeta(part))
		}
	}
	pattern.WriteString("/?$")
	ok, _ := regexp.MatchString(pattern.String(), path)
	return ok
}
