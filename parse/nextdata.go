package parse

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"golang.org/x/net/html"
)

var nextBuildID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// NextDataRequests recovers Pages Router data requests from an explicit build
// identifier and SSG/SSR metadata. Only observed same-host navigation links
// matching that page's route are used; arbitrary paths are never enumerated.
func NextDataRequests(doc *html.Node, links []base.Request, current *url.URL) []base.Request {
	var payload struct {
		BuildID string `json:"buildId"`
		Page    string `json:"page"`
		GSP     bool   `json:"gsp"`
		GSSP    bool   `json:"gssp"`
		Locale  string `json:"locale"`
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "script" {
			for _, a := range n.Attr {
				if a.Key == "id" && a.Val == "__NEXT_DATA__" {
					var text strings.Builder
					for c := n.FirstChild; c != nil; c = c.NextSibling {
						if c.Type == html.TextNode {
							text.WriteString(c.Data)
						}
					}
					_ = json.Unmarshal([]byte(text.String()), &payload)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	if !nextBuildID.MatchString(payload.BuildID) || (!payload.GSP && !payload.GSSP) || !strings.HasPrefix(payload.Page, "/") || payload.Locale != "" {
		return nil
	}
	candidates := []string{current.String()}
	for _, r := range links {
		if r.Source == "a" {
			candidates = append(candidates, r.Raw)
		}
	}
	var out []base.Request
	seen := map[string]bool{}
	for _, raw := range candidates {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		u = current.ResolveReference(u)
		if u.Scheme != current.Scheme || u.Host != current.Host || u.Fragment != "" || u.RawQuery != "" || base.IsStaticAsset(u.Path) || strings.Contains(u.Path, ".") {
			continue
		}
		query, ok := nextRouteQuery(payload.Page, u.Path)
		if !ok {
			continue
		}
		p := strings.Trim(u.EscapedPath(), "/")
		if p == "" {
			p = "index"
		}
		endpoint := "/_next/data/" + payload.BuildID + "/" + p + ".json"
		if q := query.Encode(); q != "" {
			endpoint += "?" + q
		}
		if !seen[endpoint] {
			seen[endpoint] = true
			out = append(out, base.Request{Raw: endpoint, Method: "GET", Source: "next-data:route"})
		}
	}
	return out
}

func nextRouteQuery(route, path string) (url.Values, bool) {
	pattern := strings.Split(strings.Trim(route, "/"), "/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if path == "/" {
		parts = nil
	}
	if route == "/" {
		pattern = nil
	}
	q := url.Values{}
	i := 0
	for pi, part := range pattern {
		optional := strings.HasPrefix(part, "[[...") && strings.HasSuffix(part, "]]")
		catchall := strings.HasPrefix(part, "[...") && strings.HasSuffix(part, "]")
		if optional || catchall {
			if pi != len(pattern)-1 || (!optional && i == len(parts)) {
				return nil, false
			}
			name := strings.TrimSuffix(strings.TrimPrefix(part, "[..."), "]")
			if optional {
				name = strings.TrimSuffix(strings.TrimPrefix(part, "[[..."), "]]")
			}
			if name == "" {
				return nil, false
			}
			for _, v := range parts[i:] {
				q.Add(name, v)
			}
			return q, true
		}
		if i >= len(parts) {
			return nil, false
		}
		if strings.HasPrefix(part, "[") && strings.HasSuffix(part, "]") {
			name := strings.TrimSuffix(strings.TrimPrefix(part, "["), "]")
			if name == "" {
				return nil, false
			}
			q.Add(name, parts[i])
		} else if part != parts[i] {
			return nil, false
		}
		i++
	}
	return q, i == len(parts)
}
