package parse

import (
	"bytes"
	"net/url"
	"strings"
)

// SourceMapUsesAPIEnvironment requires explicit build-time API configuration.
// It does not infer an API host from arbitrary absolute URLs in source code.
func SourceMapUsesAPIEnvironment(body []byte) bool {
	return bytes.Contains(body, []byte("VITE_API_BASE_URL"))
}

// CompiledAPIBase reads literal baseURL properties in actual JS tokens. Only a
// single unambiguous absolute HTTP base is accepted; documentation strings and
// unresolved environment expressions do not establish a base.
func CompiledAPIBase(content string) string {
	if !strings.Contains(content, "baseURL") {
		return ""
	}
	src := []byte(content)
	lexer := NewLexer(src)
	var tokens []Token
	for t := lexer.Next(); t.Kind != TokEOF; t = lexer.Next() {
		if t.Kind != TokComment {
			tokens = append(tokens, t)
		}
	}
	found := map[string]bool{}
	var objects []bool
	for i := 0; i+2 < len(tokens); i++ {
		switch tokens[i].Text(src) {
		case "{":
			client := i >= 3 && tokens[i-1].Text(src) == "(" && tokens[i-2].Text(src) == "create" && tokens[i-3].Text(src) == "."
			objects = append(objects, client)
		case "}":
			if len(objects) > 0 {
				objects = objects[:len(objects)-1]
			}
		}
		if tokens[i].Text(src) != "baseURL" || tokens[i+1].Text(src) != ":" {
			continue
		}
		if len(objects) == 0 || !objects[len(objects)-1] {
			continue
		}
		j := i + 2
		if j+2 < len(tokens) && tokens[j].Text(src) == "true" && tokens[j+1].Text(src) == "?" {
			j += 2
		}
		if tokens[j].Kind != TokString {
			return ""
		}
		u, err := url.Parse(tokens[j].Value(src))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			continue
		}
		found[strings.TrimRight(u.String(), "/")] = true
	}
	if len(found) != 1 {
		return ""
	}
	for u := range found {
		return u
	}
	return ""
}
