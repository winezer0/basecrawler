package parse

import (
	"bytes"
	"strings"
)

// nextBuildManifestRoutes reads the public Pages Router route list from
// __BUILD_MANIFEST.sortedPages. It deliberately ignores the adjacent pages
// chunk map: those values are build assets, not navigable page routes.
func (tl *tokenList) nextBuildManifestRoutes() []Route {
	if !bytes.Contains(tl.src, []byte("__BUILD_MANIFEST")) {
		return nil
	}

	seen := make(map[string]struct{})
	var routes []Route
	for i := 0; i+2 < len(tl.toks); i++ {
		if tl.toks[i].Value(tl.src) != "sortedPages" || !tl.is(i+1, ":") || !tl.is(i+2, "[") {
			continue
		}

		depth := 1
	arrayLoop:
		for j := i + 3; j < len(tl.toks); j++ {
			switch {
			case tl.is(j, "["):
				depth++
			case tl.is(j, "]"):
				depth--
				if depth == 0 {
					i = j
					break arrayLoop
				}
			case depth == 1 && tl.toks[j].Kind == TokString:
				path := nextManifestRoutePath(tl.toks[j].Value(tl.src))
				if !validRoutePath(path) {
					continue
				}
				if _, duplicate := seen[path]; duplicate {
					continue
				}
				seen[path] = struct{}{}
				routes = append(routes, Route{Path: path, Source: "next-build-manifest"})
			}
		}
	}
	return routes
}

func nextManifestRoutePath(path string) string {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "?#") {
		return ""
	}
	switch path {
	case "/_app", "/_document", "/_error", "/_middleware":
		return ""
	}

	parts := strings.Split(path, "/")
	for i, part := range parts {
		if !strings.HasPrefix(part, "[") || !strings.HasSuffix(part, "]") {
			continue
		}
		name := strings.Trim(part, "[]")
		name = strings.TrimPrefix(name, "...")
		if name == "" || strings.ContainsAny(name, "[]") {
			return ""
		}
		for _, r := range name {
			if !(r == '_' || r == '-' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
				return ""
			}
		}
		parts[i] = ":" + name
	}
	return strings.Join(parts, "/")
}
