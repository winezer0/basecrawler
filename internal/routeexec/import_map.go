package routeexec

import (
	"bytes"
	"encoding/json"
	"net/url"
	"sort"
	"strings"

	"golang.org/x/net/html"
)

type documentImportMap struct {
	imports map[string]*string
	scopes  map[string]map[string]*string
}

// Import maps come from the observed document, not framework-specific aliases.
func observedImportMap(opts ExecOptions) documentImportMap {
	result := documentImportMap{imports: map[string]*string{}, scopes: map[string]map[string]*string{}}
	if len(opts.DocumentHTML) == 0 || len(opts.DocumentHTML) > maxDocumentBytes {
		return result
	}
	doc, err := html.Parse(bytes.NewReader(opts.DocumentHTML))
	if err != nil {
		return result
	}
	base, err := url.Parse(opts.DocumentURL)
	if err != nil || base.Host == "" {
		return result
	}
	if opts.DocumentBase != "" {
		if u, e := url.Parse(opts.DocumentBase); e == nil {
			base = base.ResolveReference(u)
		}
	}
	normalize := func(entries map[string]*string) map[string]*string {
		out := map[string]*string{}
		for key, value := range entries {
			if strings.HasPrefix(key, ".") || strings.HasPrefix(key, "/") {
				if u, e := url.Parse(key); e == nil {
					key = base.ResolveReference(u).String()
				}
			}
			if value == nil {
				out[key] = nil
				continue
			}
			target, e := url.Parse(*value)
			if e != nil || !(target.IsAbs() || strings.HasPrefix(*value, ".") || strings.HasPrefix(*value, "/")) {
				out[key] = nil
				continue
			}
			resolved := base.ResolveReference(target).String()
			if strings.HasSuffix(key, "/") && !strings.HasSuffix(resolved, "/") {
				out[key] = nil
				continue
			}
			out[key] = &resolved
		}
		return out
	}
	merge := func(to, from map[string]*string) {
		for k, v := range from {
			if _, exists := to[k]; !exists {
				to[k] = v
			}
		}
	}
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "template" || n.Data == "noscript") {
			return
		}
		if n.Type == html.ElementNode && n.Data == "script" {
			kind, external := "", false
			for _, a := range n.Attr {
				if a.Key == "type" {
					kind = strings.ToLower(strings.TrimSpace(a.Val))
				}
				if a.Key == "src" {
					external = true
				}
			}
			if kind != "importmap" || external {
				return
			}
			var text strings.Builder
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.TextNode {
					text.WriteString(c.Data)
				}
			}
			var current struct {
				Imports map[string]*string            `json:"imports"`
				Scopes  map[string]map[string]*string `json:"scopes"`
			}
			if e := json.Unmarshal([]byte(text.String()), &current); e != nil {
				if opts.OnRuntimeDiagnostic != nil {
					opts.OnRuntimeDiagnostic("import_map", "invalid observed import map")
				}
				return
			}
			merge(result.imports, normalize(current.Imports))
			for scope, entries := range current.Scopes {
				if u, e := url.Parse(scope); e == nil {
					scope = base.ResolveReference(u).String()
					if result.scopes[scope] == nil {
						result.scopes[scope] = map[string]*string{}
					}
					merge(result.scopes[scope], normalize(entries))
				}
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(doc)
	return result
}

func (m documentImportMap) resolve(parent, id string) (string, bool) {
	normalized := id
	if u, e := url.Parse(id); e == nil && (u.IsAbs() || strings.HasPrefix(id, ".") || strings.HasPrefix(id, "/")) {
		if base, e := url.Parse(parent); e == nil {
			normalized = base.ResolveReference(u).String()
		}
	}
	match := func(entries map[string]*string) (string, bool) {
		if value, ok := entries[normalized]; ok {
			if value == nil {
				return "", true
			}
			return *value, true
		}
		best := ""
		for key := range entries {
			if strings.HasSuffix(key, "/") && strings.HasPrefix(normalized, key) && len(key) > len(best) {
				best = key
			}
		}
		if best == "" {
			return "", false
		}
		target := entries[best]
		if target == nil {
			return "", true
		}
		base, e := url.Parse(*target)
		if e != nil {
			return "", true
		}
		suffix, e := url.Parse(strings.TrimPrefix(normalized, best))
		if e != nil {
			return "", true
		}
		result := base.ResolveReference(suffix).String()
		if !strings.HasPrefix(result, *target) {
			return "", true
		}
		return result, true
	}
	scopes := []string{}
	for scope := range m.scopes {
		if scope == parent || strings.HasSuffix(scope, "/") && strings.HasPrefix(parent, scope) {
			scopes = append(scopes, scope)
		}
	}
	sort.Slice(scopes, func(i, j int) bool { return len(scopes[i]) > len(scopes[j]) })
	for _, scope := range scopes {
		if target, ok := match(m.scopes[scope]); ok {
			return target, true
		}
	}
	return match(m.imports)
}
