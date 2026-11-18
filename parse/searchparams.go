package parse

import (
	"net/url"
	"regexp"
	"strings"
)

var searchParamsSlot = regexp.MustCompile(`\$\{([A-Za-z_$][A-Za-z0-9_$]*)\.toString\(\)\}`)

// Recover only explicitly named URLSearchParams keys. A dynamic constructor or
// dynamic key keeps the original unresolved expression, rather than inventing
// names. The nearest declaration prevents leaking keys from another function.
func recoverSearchParams(raw string, tokens []Token, src []byte) string {
	return searchParamsSlot.ReplaceAllStringFunc(raw, func(slot string) string {
		name := searchParamsSlot.FindStringSubmatch(slot)[1]
		start := -1
		for i := len(tokens) - 5; i >= 1; i-- {
			if tokens[i].Text(src) == name && tokens[i+1].Text(src) == "=" &&
				(tokens[i-1].Text(src) == "const" || tokens[i-1].Text(src) == "let" || tokens[i-1].Text(src) == "var") {
				if tokens[i+2].Text(src) == "new" && tokens[i+3].Text(src) == "URLSearchParams" && tokens[i+4].Text(src) == "(" {
					start = i + 5
				}
				break
			}
		}
		if start < 0 || start >= len(tokens) {
			return slot
		}
		var keys []string
		add := func(key string) {
			for _, k := range keys {
				if key == k {
					return
				}
			}
			keys = append(keys, key)
		}
		end := start
		if tokens[start].Text(src) == "{" {
			depth := 1
			expect := true
			for end = start + 1; end < len(tokens) && depth > 0; end++ {
				t := tokens[end]
				text := t.Text(src)
				if depth == 1 && expect {
					if text == "}" {
						break
					}
					if t.Kind != TokString && t.Kind != TokIdent {
						return slot
					}
					if end+1 >= len(tokens) || tokens[end+1].Text(src) != ":" {
						return slot
					}
					add(t.Value(src))
					expect = false
				}
				switch text {
				case "{", "[", "(":
					depth++
				case "}", "]", ")":
					depth--
				case ",":
					if depth == 1 {
						expect = true
					}
				}
			}
		} else if tokens[start].Text(src) != ")" {
			return slot
		}
		for i := end; i+4 < len(tokens); i++ {
			if tokens[i].Text(src) != name {
				continue
			}
			if tokens[i+1].Text(src) == "=" {
				return slot
			}
			if tokens[i+1].Text(src) != "." {
				continue
			}
			method := tokens[i+2].Text(src)
			if method != "append" && method != "set" {
				continue
			}
			if tokens[i+3].Text(src) != "(" || tokens[i+4].Kind != TokString {
				return slot
			}
			add(tokens[i+4].Value(src))
		}
		if len(keys) == 0 {
			return slot
		}
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			if key == "" || !sourceMapVariable.MatchString(key) {
				return slot
			}
			parts = append(parts, url.QueryEscape(key)+"={"+key+"}")
		}
		return strings.Join(parts, "&")
	})
}
