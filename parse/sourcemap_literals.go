package parse

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsext"
)

func sourceMapAPILiterals(content, sourceName string) []base.Request {
	src := []byte(content)
	lexer := NewLexer(src)
	var tokens []Token
	for token := lexer.Next(); token.Kind != TokEOF; token = lexer.Next() {
		if token.Kind != TokComment {
			tokens = append(tokens, token)
		}
	}
	seen := make(map[string]struct{})
	var out []base.Request
	for index, token := range tokens {
		if token.Kind != TokString && token.Kind != TokTemplate {
			continue
		}
		// A concatenated fragment is not a complete endpoint. The AST path
		// recovers the full expression; emitting this fragment sends a bogus
		// extra test request to the prefix directory.
		if index+1 < len(tokens) && tokens[index+1].Text(src) == "+" || index > 0 && tokens[index-1].Text(src) == "+" {
			continue
		}
		raw := normalizeSourceMapLiteral(token.Value(src))
		raw = recoverSearchParams(raw, tokens[:index], src)
		dynamic := false
		if strings.Contains(raw, "${") {
			var ok bool
			raw, ok = replaceSourceMapExpressions(raw)
			if !ok {
				continue
			}
			dynamic = true
		}
		raw = strings.TrimSpace(raw)
		callName, inCall := sourceMapCallName(tokens, index, src)
		callMethod := sourceMapCallMethod(tokens, index, src)
		// The lexical fallback cannot distinguish HTTP verbs from getters on
		// Headers, Map or FormData. Bare keys require AST receiver evidence.
		if jsext.IsHTTPVerb(callName) && !strings.ContainsAny(raw, "/?.") {
			continue
		}
		knownRequestCall := callMethod != "" ||
			jsext.IsCommonRequestFunction(callName) || jsext.IsHTTPVerb(callName)
		if (inCall && !knownRequestCall) || (!sourceMapAPIPath(raw) && !knownRequestCall) ||
			strings.ContainsAny(raw, "\r\n\t ") || len(raw) > 2048 {
			continue
		}
		if sourceMapPathHasTemplate(raw) {
			dynamic = true
		}
		pathPart := raw
		if i := strings.IndexAny(pathPart, "?#"); i >= 0 {
			pathPart = pathPart[:i]
		}
		first := strings.SplitN(strings.TrimPrefix(pathPart, "/"), "/", 2)[0]
		prefixOnly := pathPart == "/"+first+"/" &&
			(strings.EqualFold(first, "api") || sourceMapVersionRoot(pathPart))
		if prefixOnly {
			continue
		}
		if base.IsStaticAsset(raw) {
			continue
		}
		method := callMethod
		attribute := "api-call"
		confidence := ""
		evidence := "request-call"
		if method == "" {
			attribute = "api-literal"
			// A bare endpoint-looking string has no reliable request method or
			// evidence that it is sent at runtime. Keep it as a methodless clue;
			// a recognized request call above carries its actual method.
			confidence = "clue"
			evidence = "literal"
			if dynamic {
				// Templates remain eligible for the existing testfill path, which
				// requires a concrete method when one cannot be inferred.
				method = http.MethodGet
			}
		}
		key := method + "\x00" + raw
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		if dynamic {
			confidence = "template"
		} else if attribute == "api-literal" {
			confidence = "clue"
		}
		out = append(out, base.Request{
			Raw: raw, Method: method,
			Source: "sourcemap:content", Attribute: attribute, Tag: sourceName,
			Confidence: confidence, Evidence: evidence,
			JSONBodyParams: sourceMapJSONKeys(tokens, index, src, method),
		})
	}
	return out
}

func sourceMapJSONKeys(tokens []Token, index int, src []byte, method string) []string {
	if method != "POST" && method != "PUT" && method != "PATCH" {
		return nil
	}
	if index+2 >= len(tokens) || tokens[index+1].Text(src) != "," || tokens[index+2].Text(src) != "{" {
		return nil
	}
	var keys []string
	depth, expectKey := 1, true
	for i := index + 3; i < len(tokens) && depth > 0; i++ {
		token := tokens[i]
		text := token.Text(src)
		if depth == 1 && expectKey && (token.Kind == TokIdent || token.Kind == TokString) && i+1 < len(tokens) {
			next := tokens[i+1].Text(src)
			if next == ":" || next == "," || next == "}" {
				name := token.Value(src)
				found := false
				for _, key := range keys {
					if key == name {
						found = true
					}
				}
				if !found {
					keys = append(keys, name)
				}
			}
			expectKey = false
		}
		switch text {
		case "{", "[", "(":
			depth++
		case "}", "]", ")":
			depth--
		case ",":
			if depth == 1 {
				expectKey = true
			}
		}
	}
	return keys
}

func normalizeSourceMapLiteral(value string) string {
	replacer := strings.NewReplacer(
		`\/`, `/`,
		`\x2f`, `/`, `\x2F`, `/`,
		`\u002f`, `/`, `\u002F`, `/`,
	)
	return replacer.Replace(value)
}

func replaceSourceMapExpressions(value string) (string, bool) {
	var out strings.Builder
	for i := 0; i < len(value); {
		if i+1 >= len(value) || value[i] != '$' || value[i+1] != '{' {
			out.WriteByte(value[i])
			i++
			continue
		}
		depth := 1
		j := i + 2
		for ; j < len(value) && depth > 0; j++ {
			switch value[j] {
			case '\\':
				j++
			case '{':
				depth++
			case '}':
				depth--
			}
		}
		if depth != 0 {
			return "", false
		}
		expression := strings.TrimSpace(value[i+2 : j-1])
		if sourceMapVariable.MatchString(expression) {
			parts := strings.Split(expression, ".")
			out.WriteString("{" + parts[len(parts)-1] + "}")
		} else {
			out.WriteString("EXPR")
		}
		i = j
	}
	return out.String(), true
}

var sourceMapVariable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*$`)
var sourceMapNamedSlot = regexp.MustCompile(`\{[A-Za-z_][A-Za-z0-9_]*\}`)

func sourceMapTemplateShape(raw string) string {
	return sourceMapNamedSlot.ReplaceAllString(raw, "EXPR")
}

func sourceMapSameShape(ast, literal string) bool {
	if sourceMapTemplateShape(ast) == sourceMapTemplateShape(literal) {
		return true
	}
	if strings.HasSuffix(ast, "?EXPR") {
		return sourceMapTemplateShape(strings.SplitN(ast, "?", 2)[0]) == sourceMapTemplateShape(strings.SplitN(literal, "?", 2)[0])
	}
	return false
}

// Recognize obj.post<T>('/api/...') without executing TypeScript. This is
// deliberately limited to an explicit HTTP member call and its first argument.
func sourceMapCallMethod(tokens []Token, index int, src []byte) string {
	i := index - 1
	if i < 0 || tokens[i].Text(src) != "(" {
		return ""
	}
	i--
	if i >= 0 && tokens[i].Text(src) == ">" {
		depth := 1
		for i--; i >= 0 && depth > 0; i-- {
			switch tokens[i].Text(src) {
			case ">":
				depth++
			case "<":
				depth--
			}
		}
		if depth != 0 {
			return ""
		}
	}
	if i < 2 || tokens[i].Kind != TokIdent || tokens[i-1].Text(src) != "." {
		return ""
	}
	method := strings.ToUpper(tokens[i].Text(src))
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return method
	}
	return ""
}

func sourceMapCallName(tokens []Token, index int, src []byte) (string, bool) {
	i := index - 1
	if i < 0 || tokens[i].Text(src) != "(" {
		return "", false
	}
	i--
	if i >= 0 && tokens[i].Text(src) == ">" {
		depth := 1
		for i--; i >= 0 && depth > 0; i-- {
			switch tokens[i].Text(src) {
			case ">":
				depth++
			case "<":
				depth--
			}
		}
		if depth != 0 {
			return "", true
		}
	}
	if i < 0 || tokens[i].Kind != TokIdent {
		return "", true
	}
	return tokens[i].Text(src), true
}

func sourceMapAPIPath(raw string) bool {
	if !strings.HasPrefix(raw, "/") {
		return false
	}
	pathPart := raw
	if i := strings.IndexAny(pathPart, "?#"); i >= 0 {
		pathPart = pathPart[:i]
	}
	first := strings.SplitN(strings.TrimPrefix(pathPart, "/"), "/", 2)[0]
	if strings.EqualFold(first, "api") {
		return true
	}
	return sourceMapVersionRoot(pathPart)
}

func sourceMapVersionRoot(pathPart string) bool {
	first := strings.SplitN(strings.TrimPrefix(pathPart, "/"), "/", 2)[0]
	if len(first) < 2 || first[0] != 'v' && first[0] != 'V' {
		return false
	}
	for _, ch := range first[1:] {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

func sourceMapPathHasTemplate(raw string) bool {
	if strings.ContainsAny(raw, "{}*") || strings.Contains(raw, "EXPR") {
		return true
	}
	pathPart := raw
	if i := strings.IndexAny(pathPart, "?#"); i >= 0 {
		pathPart = pathPart[:i]
	}
	for _, segment := range strings.Split(pathPart, "/") {
		if len(segment) > 1 && segment[0] == ':' {
			return true
		}
	}
	return false
}
