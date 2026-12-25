package goja

import (
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"

	"github.com/winezer0/basecrawler/internal/jsext"
	"github.com/winezer0/basecrawler/internal/jslex"
)

// recoverStatements omits whole invalid top-level statements; it never inserts
// code or reconstructs an endpoint. Ambiguous lexical input declines recovery.
func recoverStatements(src []byte) (*ast.Program, []byte, []string) {
	if len(src) > 256<<10 {
		return nil, nil, nil
	}
	var ends []int
	var stack []byte
	for i := 0; i < len(src); i++ {
		c := src[i]
		if c == '`' || c == '\\' {
			return nil, nil, nil
		}
		if c == '\'' || c == '"' {
			quote := c
			i++
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == quote {
					break
				}
				i++
			}
			if i >= len(src) {
				return nil, nil, nil
			}
			continue
		}
		if c == '/' {
			if i+1 >= len(src) {
				return nil, nil, nil
			}
			switch src[i+1] {
			case '/':
				i += 2
				for i < len(src) && src[i] != '\n' {
					i++
				}
				continue
			case '*':
				i += 2
				for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
					i++
				}
				if i+1 >= len(src) {
					return nil, nil, nil
				}
				i++
				continue
			default:
				return nil, nil, nil
			}
		}
		switch c {
		case '(', '[', '{':
			stack = append(stack, c)
		case ')', ']', '}':
			if len(stack) == 0 {
				return nil, nil, nil
			}
			op := stack[len(stack)-1]
			if !(op == '(' && c == ')' || op == '[' && c == ']' || op == '{' && c == '}') {
				return nil, nil, nil
			}
			stack = stack[:len(stack)-1]
		case ';':
			if len(stack) == 0 {
				ends = append(ends, i+1)
			}
		}
	}
	if len(stack) > 0 {
		return nil, nil, nil
	}
	ends = append(ends, len(src))
	prepared := append([]byte(nil), src...)
	start := 0
	bad := 0
	names := map[string]bool{}
	for _, end := range ends {
		part := src[start:end]
		if _, err := parser.ParseFile(nil, "", part, 0); err != nil {
			bad++
			if bad > 16 {
				return nil, nil, nil
			}
			for i := start; i < end; {
				if identifierByte(src[i]) {
					j := i + 1
					for j < end && identifierByte(src[j]) {
						j++
					}
					names[string(src[i:j])] = true
					i = j
				} else {
					i++
				}
			}
			for i := start; i < end; i++ {
				if prepared[i] != '\n' && prepared[i] != '\r' {
					prepared[i] = ' '
				}
			}
		}
		start = end
	}
	if bad == 0 {
		return nil, nil, nil
	}
	program, err := parser.ParseFile(nil, "", prepared, 0)
	if err != nil {
		return nil, nil, nil
	}
	var damaged []string
	for name := range names {
		if strings.Trim(name, "0123456789") != "" {
			damaged = append(damaged, name)
		}
	}
	return program, prepared, damaged
}
func identifierByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '$' || c >= 0x80
}

func recoverLiteralClues(src []byte) []jsext.Request {
	lexer := jslex.NewLexer(src)
	var out []jsext.Request
	for {
		token := lexer.Next()
		if token.Kind == jslex.TokEOF {
			break
		}
		if token.Kind != jslex.TokString || token.End-token.Start < 2 || src[token.Start] != src[token.End-1] {
			continue
		}
		raw := token.Value(src)
		if urlLike(raw) {
			out = append(out, jsext.Request{URL: raw, Confidence: "clue", Evidence: jsext.EvidenceLiteral})
		}
	}
	return jsext.Dedup(out)
}
