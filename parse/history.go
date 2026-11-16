package parse

import (
	"net/url"
	"strings"
)

// historyRoutes extracts only the literal third argument of history calls.
// Reuse bundle lexing so comments, strings, regexes and nested state objects do
// not look like calls. No expression evaluation or script execution is needed.
func (tl *tokenList) historyRoutes() []Route {
	var out []Route
	seen := map[string]bool{}
	for i := 0; i+4 < len(tl.toks); i++ {
		if !tl.identIs(i, "history") || !tl.is(i+1, ".") ||
			(!tl.identIs(i+2, "pushState") && !tl.identIs(i+2, "replaceState")) || !tl.is(i+3, "(") {
			continue
		}
		// Accept history, window.history and globalThis.history, not foo.history.
		if tl.is(i-1, ".") {
			if (!tl.identIs(i-2, "window") && !tl.identIs(i-2, "globalThis")) || tl.is(i-3, ".") {
				continue
			}
		}
		arg, j := 0, i+4
		for ; j < len(tl.toks) && arg < 2; j++ {
			if tl.is(j, "(") || tl.is(j, "[") || tl.is(j, "{") {
				end := tl.matchClose(j)
				if end < 0 {
					break
				}
				j = end
			} else if tl.is(j, ",") {
				arg++
			} else if tl.is(j, ")") || tl.is(j, ";") {
				break
			}
		}
		if arg != 2 || tl.kind(j) != TokString || !tl.is(j+1, ")") {
			continue
		}
		token := tl.toks[j]
		if token.End-token.Start < 2 || tl.src[token.Start] != tl.src[token.End-1] {
			continue // unterminated string
		}
		raw := tl.value(j)
		// Escaped and computed URLs are intentionally left to other extractors.
		if raw == "" || len(raw) > 2048 || strings.ContainsAny(raw, "\\\r\n\t ${}") {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		source := "history." + tl.text(i+2)
		key := raw + "\x00" + source
		if !seen[key] {
			seen[key] = true
			out = append(out, Route{Path: raw, Source: source})
		}
	}
	return out
}
