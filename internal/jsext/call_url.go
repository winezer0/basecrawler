package jsext

import "strings"

// TrimCallURL removes surrounding C0/space characters as browser URL parsing
// does. Internal spaces and explicit percent encoding are left unchanged.
func TrimCallURL(raw string) string {
	return strings.TrimFunc(raw, func(r rune) bool { return r <= 0x20 })
}

// NavigationPath permits concrete single-directory paths at navigation sinks,
// without loosening the heuristics used for unrelated string literals.
func NavigationPath(raw string) bool {
	return strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") &&
		!strings.ContainsAny(raw, " \t\r\n*") && !strings.Contains(raw, "EXPR")
}
