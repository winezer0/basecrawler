package parse

import (
	"net/url"
	"path"
	"strings"

	"github.com/winezer0/basecrawler/base"
)

type mapModule struct {
	src         []byte
	tokens      []Token
	clients     map[string]string
	exports     map[string]string
	environment map[string]bool
}

// mapClientModules binds literal clients within their source module. Imports
// are resolved only against unambiguous embedded relative source paths.
func mapClientModules(doc sourceMapDoc) map[string]*mapModule {
	modules := map[string]*mapModule{}
	for i, content := range doc.SourcesContent {
		if content == nil || i >= len(doc.Sources) || isDependencySource(doc.Sources[i]) {
			continue
		}
		name := path.Clean(strings.ReplaceAll(doc.Sources[i], `\`, "/"))
		m := &mapModule{src: []byte(*content), clients: map[string]string{}, exports: map[string]string{}, environment: map[string]bool{}}
		m.tokens = literalTokens(m.src)
		ts := m.tokens
		for j := 4; j+2 < len(ts); j++ {
			if ts[j].Text(m.src) != "create" || ts[j-1].Text(m.src) != "." || ts[j-3].Text(m.src) != "=" || ts[j-4].Kind != TokIdent || ts[j+1].Text(m.src) != "(" {
				continue
			}
			binding := ts[j-4].Text(m.src)
			end := j + 1
			depth := 0
			for ; end < len(ts); end++ {
				switch ts[end].Text(m.src) {
				case "(":
					depth++
				case ")":
					depth--
				}
				if depth == 0 {
					break
				}
			}
			if end >= len(ts) {
				continue
			}
			value := CompiledAPIBase(string(m.src[ts[j-2].Start:ts[end].End]))
			for k := j + 2; k < end; k++ {
				if k > 1 && ts[k].Kind == TokIdent && ts[k-1].Text(m.src) == "." && ts[k-2].Text(m.src) == "env" {
					name := strings.ToUpper(ts[k].Text(m.src))
					if strings.Contains(name, "API") || strings.Contains(name, "BASE_URL") {
						m.environment[binding] = true
					}
				}
			}
			if _, dup := m.clients[binding]; dup {
				value = ""
			}
			m.clients[binding] = value
		}
		for j := 0; j+2 < len(ts); j++ {
			if ts[j].Text(m.src) != "export" {
				continue
			}
			if ts[j+1].Text(m.src) == "default" && ts[j+2].Kind == TokIdent {
				m.exports["default"] = ts[j+2].Text(m.src)
			}
			if ts[j+1].Text(m.src) == "const" || ts[j+1].Text(m.src) == "let" || ts[j+1].Text(m.src) == "var" {
				m.exports[ts[j+2].Text(m.src)] = ts[j+2].Text(m.src)
			}
			if ts[j+1].Text(m.src) == "{" {
				for k := j + 2; k < len(ts) && ts[k].Text(m.src) != "}"; k++ {
					if ts[k].Kind != TokIdent {
						continue
					}
					local := ts[k].Text(m.src)
					exported := local
					if k+2 < len(ts) && ts[k+1].Text(m.src) == "as" {
						exported = ts[k+2].Text(m.src)
						k += 2
					}
					m.exports[exported] = local
				}
			}
		}
		modules[name] = m
	}
	// Imports may form short chains. Unresolved or cyclic bindings remain empty.
	for pass := 0; pass < 8; pass++ {
		changed := false
		for name, m := range modules {
			ts := m.tokens
			for j := 0; j+3 < len(ts); j++ {
				if ts[j].Text(m.src) != "import" || ts[j+1].Text(m.src) == "(" {
					continue
				}
				end := j + 1
				for end < len(ts) && ts[end].Text(m.src) != "from" && ts[end].Text(m.src) != ";" {
					end++
				}
				if end+1 >= len(ts) || ts[end].Text(m.src) != "from" || ts[end+1].Kind != TokString {
					continue
				}
				raw := ts[end+1].Value(m.src)
				if !strings.HasPrefix(raw, ".") {
					continue
				}
				resolved := path.Clean(path.Join(path.Dir(name), raw))
				var imported *mapModule
				for module, other := range modules {
					if module == resolved || strings.TrimSuffix(module, path.Ext(module)) == resolved {
						if imported != nil {
							imported = nil
							break
						}
						imported = other
					}
				}
				if imported == nil {
					continue
				}
				bind := func(local, exported string) {
					original := imported.exports[exported]
					value, ok := imported.clients[original]
					if !ok {
						return
					}
					if old, exists := m.clients[local]; !exists || old != value {
						m.clients[local] = value
						m.environment[local] = imported.environment[original]
						changed = true
					}
				}
				if ts[j+1].Kind == TokIdent {
					bind(ts[j+1].Text(m.src), "default")
				}
				for k := j + 1; k < end; k++ {
					if ts[k].Text(m.src) != "{" {
						continue
					}
					for k++; k < end && ts[k].Text(m.src) != "}"; k++ {
						if ts[k].Kind != TokIdent {
							continue
						}
						exported, local := ts[k].Text(m.src), ts[k].Text(m.src)
						if k+2 < end && ts[k+1].Text(m.src) == "as" {
							local = ts[k+2].Text(m.src)
							k += 2
						}
						bind(local, exported)
					}
				}
			}
		}
		if !changed {
			break
		}
	}
	return modules
}

func bindMapClient(req base.Request, m *mapModule) []base.Request {
	if m == nil || len(m.clients) == 0 || strings.HasPrefix(req.Raw, "http") {
		return []base.Request{req}
	}
	var out []base.Request
	matched := false
	seen := map[string]bool{}
	ts, src := m.tokens, m.src
	for i := 0; i+4 < len(ts); i++ {
		binding := ts[i].Text(src)
		b, exists := m.clients[binding]
		if !exists || ts[i+1].Text(src) != "." || strings.ToUpper(ts[i+2].Text(src)) != req.Method || ts[i+3].Text(src) != "(" {
			continue
		}
		arg := ts[i+4]
		if arg.Kind != TokString && arg.Kind != TokTemplate {
			continue
		}
		raw := normalizeSourceMapLiteral(arg.Value(src))
		if strings.Contains(raw, "${") {
			var ok bool
			raw, ok = replaceSourceMapExpressions(raw)
			if !ok {
				continue
			}
		}
		// Concatenated suffixes match only an AST-recovered dynamic endpoint.
		if i+5 < len(ts) && ts[i+5].Text(src) == "+" {
			raw += "EXPR"
		}
		if !sourceMapSameShape(raw, req.Raw) {
			continue
		}
		matched = true
		unsafeBinding := false
		// Reassignment and a shadowed client parameter are ambiguous; don't send.
		for j, t := range ts {
			if t.Kind != TokIdent || t.Text(src) != binding {
				continue
			}
			if j+1 < len(ts) && ts[j+1].Text(src) == "=" && !(j+4 < len(ts) && ts[j+4].Text(src) == "create") {
				b = ""
				unsafeBinding = true
			}
			if j > 0 && j+1 < len(ts) && (ts[j-1].Text(src) == "(" || ts[j-1].Text(src) == ",") && (ts[j+1].Text(src) == ")" || ts[j+1].Text(src) == ",") {
				b = ""
				unsafeBinding = true
			}
		}
		copy := req
		if b == "" {
			if unsafeBinding || len(m.clients) > 1 || !m.environment[binding] {
				copy.Confidence = "clue"
			} else if copy.Confidence == "clue" {
				// A single recognized API client whose baseURL comes from a build
				// environment variable is unresolved here, but the crawler can
				// correlate it with a sibling compiled bundle. Keep it eligible for
				// that context pass instead of dropping it as an ordinary clue.
				copy.Confidence = ""
			}
		} else {
			u, e := url.Parse(req.Raw)
			if e != nil {
				continue
			}
			copy.Raw = strings.TrimRight(b, "/") + "/" + strings.TrimLeft(u.EscapedPath(), "/")
			if u.RawQuery != "" {
				copy.Raw += "?" + u.RawQuery
			}
			// Preserve named templates instead of percent-encoding them.
			copy.Raw = strings.ReplaceAll(strings.ReplaceAll(copy.Raw, "%7B", "{"), "%7D", "}")
		}
		if !seen[copy.Raw+copy.Confidence] {
			seen[copy.Raw+copy.Confidence] = true
			out = append(out, copy)
		}
	}
	if matched {
		return out
	}
	return []base.Request{req}
}
