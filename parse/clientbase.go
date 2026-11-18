package parse

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strings"
)

// SourceMapUsesAPIEnvironment requires explicit build-time API configuration.
// It does not infer an API host from arbitrary absolute URLs in source code.
func SourceMapUsesAPIEnvironment(body []byte) bool {
	if !bytes.Contains(body, []byte("baseURL")) {
		return false
	}
	var doc sourceMapDoc
	if json.Unmarshal(body, &doc) != nil {
		return false
	}
	for _, content := range doc.SourcesContent {
		if content == nil || !strings.Contains(*content, "baseURL") {
			continue
		}
		src := []byte(*content)
		ts := literalTokens(src)
		for i, t := range ts {
			if t.Value(src) != "baseURL" || i+1 >= len(ts) || ts[i+1].Text(src) != ":" {
				continue
			}
			for j := i + 2; j < len(ts) && j < i+24; j++ {
				if ts[j].Text(src) == "," || ts[j].Text(src) == "}" {
					break
				}
				if j >= 2 && ts[j].Kind == TokIdent && ts[j-1].Text(src) == "." && ts[j-2].Text(src) == "env" {
					name := strings.ToUpper(ts[j].Text(src))
					if strings.Contains(name, "API") || strings.Contains(name, "BASE_URL") {
						return true
					}
				}
			}
		}
	}
	return false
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
		knownTrue := false
		if j+2 < len(tokens) && tokens[j].Text(src) == "true" && tokens[j+1].Text(src) == "?" {
			knownTrue = true
			j += 2
		}
		if tokens[j].Kind != TokString {
			return ""
		}
		value := tokens[j].Value(src)
		j++
		for j+1 < len(tokens) && tokens[j].Text(src) == "+" && tokens[j+1].Kind == TokString {
			value += tokens[j+1].Value(src)
			j += 2
		}
		if j >= len(tokens) {
			return ""
		}
		next := tokens[j].Text(src)
		truthyOr := next == "||" || next == "|" && j+1 < len(tokens) && tokens[j+1].Text(src) == "|"
		if next != "," && next != "}" && !truthyOr && !(knownTrue && next == ":") {
			return ""
		}
		u, err := url.Parse(value)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return ""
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
