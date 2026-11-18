package testfill

import (
	"net/url"
	"strings"
)

// fillURLTemplate treats path segments and query values separately. EXPR is
// the legacy AST placeholder; named placeholders retain more useful types.
func fillURLTemplate(raw string, src ValueSource) (string, string) {
	u, err := url.Parse(raw)
	if err != nil {
		return raw, "unresolved_template: invalid URL"
	}
	if hasTemplate(u.Host) || hasTemplate(u.Scheme) {
		return raw, "unresolved_template: unknown origin"
	}
	originalPath := u.Path
	u.Path = FillTemplate(u.Path, src)
	segments := strings.Split(u.Path, "/")
	for i, segment := range segments {
		if segment == "EXPR" {
			segments[i] = src.Next(kindInt)
		}
	}
	u.Path = strings.Join(segments, "/")
	if u.Path != originalPath {
		u.RawPath = ""
	}
	if hasTemplate(u.Path) {
		return raw, "unresolved_template: incomplete path expression"
	}
	if u.RawQuery != "" {
		parts := strings.Split(u.RawQuery, "&")
		for i, part := range parts {
			key, value, hasValue := strings.Cut(part, "=")
			name, keyErr := url.QueryUnescape(key)
			decoded, valueErr := url.QueryUnescape(value)
			if keyErr != nil || valueErr != nil || hasTemplate(name) {
				return raw, "unresolved_template: unknown query parameter name"
			}
			if !hasValue {
				continue
			}
			if decoded == "EXPR" {
				decoded = src.Next(valueKind(name))
			} else {
				decoded = FillTemplate(decoded, src)
			}
			if hasTemplate(decoded) {
				return raw, "unresolved_template: incomplete query value"
			}
			// Preserve existing query encodings unless a value was filled.
			original, _ := url.QueryUnescape(value)
			if decoded != original {
				parts[i] = key + "=" + url.QueryEscape(decoded)
			}
		}
		u.RawQuery = strings.Join(parts, "&")
	}
	return u.String(), ""
}

func hasTemplate(value string) bool {
	return strings.Contains(value, "EXPR") || strings.ContainsAny(value, "{}")
}

func unresolvedURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return true
	}
	query, _ := url.QueryUnescape(u.RawQuery)
	return hasTemplate(u.Host) || hasTemplate(u.Path) || hasTemplate(query)
}
