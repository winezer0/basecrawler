package parse

import (
	"math"
	"sort"
	"strconv"
	"strings"
)

type filenamePart struct {
	text     string
	id       bool
	lookup   map[string]string
	fallback bool
}

func looksLikeFile(value string) bool {
	value = strings.ToLower(value)
	for _, ext := range []string{".js", ".mjs", ".css", ".jsx", ".ts"} {
		if strings.HasSuffix(value, ext) {
			return true
		}
	}
	return false
}

type chunkExpr struct {
	parts []filenamePart
	keys  map[string]bool
}

type filenameParser struct {
	tl       *tokenList
	pos, end int
	param    string
	keys     map[string]bool
	depth    int
}

// parseWebpackFilename recognizes pure filename expressions, never executes JS
// and never substitutes an unknown identifier with a chunk ID.
func (tl *tokenList) parseWebpackFilename(start, end int) (chunkExpr, bool) {
	expr, ok := tl.parseWebpackFilenameExpr(start, end)
	return expr, ok && len(expr.keys) > 0
}

func (tl *tokenList) parseWebpackFilenameExpr(start, end int) (chunkExpr, bool) {
	param := ""
	if tl.identIs(start, "function") {
		start++
		if tl.kind(start) == TokIdent {
			start++
		}
		if !tl.is(start, "(") || tl.kind(start+1) != TokIdent || !tl.is(start+2, ")") {
			return chunkExpr{}, false
		}
		param, start = tl.text(start+1), start+3
	} else if tl.kind(start) == TokIdent && tl.is(start+1, "=") && tl.is(start+2, ">") {
		param, start = tl.text(start), start+3
	} else if tl.is(start, "(") && tl.kind(start+1) == TokIdent && tl.is(start+2, ")") && tl.is(start+3, "=") && tl.is(start+4, ">") {
		param, start = tl.text(start+1), start+5
	}
	if param == "" {
		return chunkExpr{}, false
	}
	if tl.is(start, "{") {
		close := tl.matchClose(start)
		if close < 0 || !tl.identIs(start+1, "return") {
			return chunkExpr{}, false
		}
		start += 2
		if close-1 < end {
			end = close - 1
		}
	}
	if tl.is(end, ";") {
		end--
	}
	p := filenameParser{tl: tl, pos: start, end: end, param: param, keys: map[string]bool{}}
	parts, ok := p.expression()
	if !ok || p.pos != end+1 {
		return chunkExpr{}, false
	}
	stringValue := false
	for index, part := range parts {
		knownString := !part.id && (part.lookup == nil || !part.fallback)
		if index > 0 && !stringValue && !knownString {
			return chunkExpr{}, false
		}
		stringValue = stringValue || knownString
	}
	return chunkExpr{parts: parts, keys: p.keys}, true
}

func (p *filenameParser) expression() ([]filenamePart, bool) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 32 {
		return nil, false
	}
	parts, ok := p.term()
	if !ok {
		return nil, false
	}
	for p.pos <= p.end && p.tl.is(p.pos, "+") {
		p.pos++
		next, valid := p.term()
		if !valid {
			return nil, false
		}
		parts = append(parts, next...)
	}
	if p.tl.is(p.pos, "|") && p.tl.is(p.pos+1, "|") {
		if len(parts) != 1 || parts[0].lookup == nil || !p.tl.identIs(p.pos+2, p.param) {
			return nil, false
		}
		parts[0].fallback = true
		p.pos += 3
	}
	return parts, true
}

func (p *filenameParser) term() ([]filenamePart, bool) {
	if p.pos > p.end {
		return nil, false
	}
	i := p.pos
	tl := p.tl
	if tl.is(i, "(") {
		if parts, ok := p.lookupTerm(); ok {
			return parts, true
		}
		p.pos++
		parts, ok := p.expression()
		if !ok || !tl.is(p.pos, ")") {
			return nil, false
		}
		p.pos++
		return parts, true
	}
	if tl.kind(i) == TokString {
		p.pos++
		return []filenamePart{{text: tl.value(i)}}, true
	}
	if tl.identIs(i, p.param) {
		p.pos++
		return []filenamePart{{id: true}}, true
	}
	if tl.is(i, "{") {
		return p.lookupTerm()
	}
	if tl.kind(i) == TokTemplate {
		raw := tl.value(i)
		var parts []filenamePart
		for {
			at := strings.Index(raw, "${")
			if at < 0 {
				parts = append(parts, filenamePart{text: raw})
				break
			}
			parts = append(parts, filenamePart{text: raw[:at]})
			raw = raw[at+2:]
			end := strings.IndexByte(raw, '}')
			if end < 0 || strings.TrimSpace(raw[:end]) != p.param {
				return nil, false
			}
			parts = append(parts, filenamePart{id: true})
			raw = raw[end+1:]
		}
		p.pos++
		return parts, true
	}
	return nil, false
}

// A pure object table can be grouped before indexing. The index must still be
// the filename parameter, and all grouping must close immediately after the table.
func (p *filenameParser) lookupTerm() ([]filenamePart, bool) {
	tl, open, groups := p.tl, p.pos, 0
	for tl.is(open, "(") {
		groups++
		if p.depth+groups > 32 {
			return nil, false
		}
		open++
	}
	if !tl.is(open, "{") {
		return nil, false
	}
	close := tl.matchClose(open)
	if close < 0 {
		return nil, false
	}
	index := close + 1
	for group := 0; group < groups; group++ {
		if !tl.is(index, ")") {
			return nil, false
		}
		index++
	}
	if index+2 > p.end || !tl.is(index, "[") || !tl.identIs(index+1, p.param) || !tl.is(index+2, "]") {
		return nil, false
	}
	table := map[string]string{}
	for j := open + 1; j < close; {
		if tl.kind(j) != TokString && tl.kind(j) != TokNumber && tl.kind(j) != TokIdent {
			return nil, false
		}
		if !tl.is(j+1, ":") || tl.kind(j+2) != TokString {
			return nil, false
		}
		key := tl.value(j)
		if tl.kind(j) == TokNumber {
			var valid bool
			key, valid = filenameNumberKey(key)
			if !valid {
				return nil, false
			}
		}
		// __proto__ literal setters do not define an own data property.
		if _, exists := table[key]; exists || key == "__proto__" {
			return nil, false
		}
		table[key] = tl.value(j + 2)
		j += 3
		if j < close {
			if !tl.is(j, ",") {
				return nil, false
			}
			j++
		}
	}
	if len(table) == 0 {
		return nil, false
	}
	for key := range table {
		p.keys[key] = true
	}
	p.pos = index + 3
	return []filenamePart{{lookup: table}}, true
}

// JavaScript numeric object keys are strings of the numeric value, not of
// its source spelling (5e3 and 5000 select the same property).
func filenameNumberKey(raw string) (string, bool) {
	if len(raw) > 2 && raw[0] == '0' && strings.ContainsAny(raw[1:2], "xXoObB") {
		value, err := strconv.ParseUint(raw, 0, 53)
		return strconv.FormatUint(value, 10), err == nil
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 9007199254740991 || math.Trunc(value) != value {
		return "", false
	}
	return strconv.FormatFloat(value, 'f', 0, 64), true
}

func (e chunkExpr) render(publicPath string) []Chunk {
	keys := make([]string, 0, len(e.keys))
	for key := range e.keys {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var out []Chunk
	for _, key := range keys {
		var b strings.Builder
		valid := true
		name := ""
		for _, part := range e.parts {
			switch {
			case part.id:
				b.WriteString(key)
			case part.lookup != nil:
				value, exists := part.lookup[key]
				if part.fallback {
					name = value
					if value == "" {
						value = key
						exists = true
					}
				}
				if !exists {
					valid = false
					break
				}
				b.WriteString(value)
			default:
				b.WriteString(part.text)
			}
			if !valid {
				break
			}
		}
		if valid && b.Len() > 0 {
			out = append(out, Chunk{Path: joinURL(publicPath, b.String()), ID: key, Name: name, Source: "webpack.u"})
		}
	}
	return out
}
