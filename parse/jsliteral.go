package parse

import (
	"strconv"
	"strings"
)

// literalTokens reads data only. It never evaluates calls, property access or JS.
func literalTokens(src []byte) []Token {
	var out []Token
	l := NewLexer(src)
	for t := l.Next(); t.Kind != TokEOF; t = l.Next() {
		if t.Kind != TokComment {
			out = append(out, t)
		}
	}
	return out
}

func jsLiteral(src []byte, ts []Token, pos *int, depth int) (any, bool) {
	if depth > 32 || *pos >= len(ts) {
		return nil, false
	}
	t := ts[*pos]
	*pos++
	s := t.Text(src)
	if t.Kind == TokString || t.Kind == TokTemplate {
		if t.Kind == TokTemplate && strings.Contains(t.Value(src), "${") {
			return nil, false
		}
		if strings.HasPrefix(s, `"`) {
			v, err := strconv.Unquote(s)
			return v, err == nil
		}
		v := t.Value(src)
		if strings.Contains(v, `\`) {
			return nil, false
		}
		return v, true
	}
	if t.Kind == TokNumber {
		v, e := strconv.Atoi(s)
		return v, e == nil
	}
	switch s {
	case "null":
		return nil, true
	case "-", "~":
		if *pos >= len(ts) || ts[*pos].Kind != TokNumber {
			return nil, false
		}
		v, e := strconv.Atoi(ts[*pos].Text(src))
		*pos++
		if s == "-" {
			return -v, e == nil
		}
		return ^v, e == nil
	case "[":
		var out []any
		for *pos < len(ts) && ts[*pos].Text(src) != "]" {
			if ts[*pos].Text(src) == "," {
				out = append(out, nil)
				*pos++
				continue
			}
			v, ok := jsLiteral(src, ts, pos, depth+1)
			if !ok {
				return nil, false
			}
			out = append(out, v)
			if *pos < len(ts) && ts[*pos].Text(src) == "," {
				*pos++
			} else {
				break
			}
		}
		if *pos >= len(ts) || ts[*pos].Text(src) != "]" {
			return nil, false
		}
		*pos++
		return out, true
	case "{":
		out := map[string]any{}
		for *pos < len(ts) && ts[*pos].Text(src) != "}" {
			key, ok := jsLiteral(src, ts, pos, depth+1)
			if !ok {
				return nil, false
			}
			name, ok := key.(string)
			if !ok || *pos >= len(ts) || ts[*pos].Text(src) != ":" {
				return nil, false
			}
			*pos++
			v, ok := jsLiteral(src, ts, pos, depth+1)
			if !ok {
				return nil, false
			}
			if _, dup := out[name]; dup {
				return nil, false
			}
			out[name] = v
			if *pos < len(ts) && ts[*pos].Text(src) == "," {
				*pos++
			} else {
				break
			}
		}
		if *pos >= len(ts) || ts[*pos].Text(src) != "}" {
			return nil, false
		}
		*pos++
		return out, true
	}
	return nil, false
}

// exportedLiteral also handles minified `export { a as dictionary }` bindings.
func exportedLiteral(src []byte, ts []Token, name string) (any, bool) {
	binding := ""
	for i := 0; i < len(ts); i++ {
		if ts[i].Text(src) != "export" {
			continue
		}
		if i+3 < len(ts) && ts[i+1].Text(src) == "const" && ts[i+2].Text(src) == name && ts[i+3].Text(src) == "=" {
			binding = name
		}
		if i+1 < len(ts) && ts[i+1].Text(src) == "{" {
			for j := i + 2; j < len(ts) && ts[j].Text(src) != "}"; j++ {
				if j+2 < len(ts) && ts[j+1].Text(src) == "as" && ts[j+2].Text(src) == name {
					binding = ts[j].Text(src)
				}
				if ts[j].Text(src) == name && (j == i+2 || ts[j-1].Text(src) == ",") && j+1 < len(ts) && (ts[j+1].Text(src) == "," || ts[j+1].Text(src) == "}") {
					binding = name
				}
			}
		}
	}
	if binding == "" {
		return nil, false
	}
	var value any
	found := false
	for i := 0; i+2 < len(ts); i++ {
		if ts[i].Kind == TokIdent && ts[i].Text(src) == binding && ts[i+1].Text(src) == "=" {
			pos := i + 2
			v, ok := jsLiteral(src, ts, &pos, 0)
			if !ok || found || pos >= len(ts) || !strings.Contains(",;", ts[pos].Text(src)) {
				return nil, false
			}
			value, found = v, true
		}
	}
	return value, found
}
