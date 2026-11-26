package parse

import (
	"path"
	"strings"
)

const (
	maxSourceMapHelperDepth = 8
	maxSourceMapHelperCalls = 256
	maxSourceMapHelperSize  = 1 << 20
)

type sourceMapHelperRef struct {
	spec   string
	export string
}

type sourceMapHelperExport struct {
	local     string
	ref       *sourceMapHelperRef
	ambiguous bool
}

type sourceMapHelperFunction struct {
	name      string
	params    []string
	bodyStart int
	bodyEnd   int
}

type sourceMapHelperModule struct {
	name      string
	src       []byte
	tokens    []Token
	imports   map[string]sourceMapHelperRef
	exports   map[string]sourceMapHelperExport
	functions map[string]*sourceMapHelperFunction
	clients   map[string]bool
	clientMap *mapModule
	ambiguous bool
}

type sourceMapHelperCall struct {
	local     string
	start     int
	callEnd   int
	args      []string
	argRanges [][2]int
}

type sourceMapHelperBudget struct {
	calls int
}

func sourceMapHelperModules(doc sourceMapDoc, clientModules map[string]*mapModule) map[string]*sourceMapHelperModule {
	if len(doc.SourcesContent) > 1024 {
		return nil
	}
	modules := make(map[string]*sourceMapHelperModule)
	for i, content := range doc.SourcesContent {
		if content == nil || i >= len(doc.Sources) || isDependencySource(doc.Sources[i]) || len(*content) > maxSourceMapHelperSize {
			continue
		}
		name := sourceMapModuleName(doc.Sources[i])
		if name == "" {
			continue
		}
		if previous := modules[name]; previous != nil {
			previous.ambiguous = true
			continue
		}
		module := &sourceMapHelperModule{
			name:      name,
			src:       []byte(*content),
			imports:   make(map[string]sourceMapHelperRef),
			exports:   make(map[string]sourceMapHelperExport),
			functions: make(map[string]*sourceMapHelperFunction),
			clients:   make(map[string]bool),
		}
		if clientModule := clientModules[name]; clientModule != nil {
			module.clientMap = clientModule
			for binding := range clientModule.clients {
				module.clients[strings.ToLower(binding)] = true
			}
		}
		module.tokens = literalTokens(module.src)
		parseSourceMapHelperFunctions(module)
		parseSourceMapHelperBindings(module)
		modules[name] = module
	}
	return modules
}

func sourceMapModuleName(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, `\`, "/"))
	if name == "" {
		return ""
	}
	return path.Clean(name)
}

func sourceMapHasStaticImports(src []byte) bool {
	ts := literalTokens(src)
	for i := 0; i+1 < len(ts); i++ {
		if ts[i].Text(src) == "import" && ts[i+1].Text(src) != "(" && ts[i+1].Text(src) != "." {
			return true
		}
	}
	return false
}

func parseSourceMapHelperFunctions(module *sourceMapHelperModule) {
	ts, src := module.tokens, module.src
	for i := 0; i < len(ts); i++ {
		if ts[i].Text(src) == "function" {
			nameAt := i + 1
			if nameAt < len(ts) && ts[nameAt].Text(src) == "*" {
				nameAt++
			}
			if nameAt < len(ts) && ts[nameAt].Kind == TokIdent {
				if fn, next, ok := parseSourceMapFunction(ts, src, nameAt, nameAt+1); ok {
					addSourceMapFunction(module, fn)
					i = next - 1
				}
			}
			continue
		}
		if ts[i].Text(src) != "const" && ts[i].Text(src) != "let" && ts[i].Text(src) != "var" {
			continue
		}
		if i+2 >= len(ts) || ts[i+1].Kind != TokIdent || ts[i+2].Text(src) != "=" {
			continue
		}
		name := ts[i+1].Text(src)
		at := i + 3
		if at < len(ts) && ts[at].Text(src) == "async" {
			at++
		}
		open, close, arrowAt, ok := sourceMapArrowParams(ts, src, at)
		if !ok || !sourceMapArrowAt(ts, src, arrowAt) {
			continue
		}
		var params []string
		var paramsOK bool
		if ts[open].Text(src) == "(" {
			params, paramsOK = sourceMapHelperParams(ts, src, open, close)
		} else {
			params, paramsOK = []string{ts[open].Text(src)}, ts[open].Kind == TokIdent
		}
		if !paramsOK {
			continue
		}
		bodyAt := arrowAt + 2
		if bodyAt >= len(ts) {
			continue
		}
		fn, endAt, bodyOK := sourceMapArrowBody(name, params, ts, src, bodyAt)
		if bodyOK {
			addSourceMapFunction(module, fn)
			i = maxInt(i, endAt-1)
		}
	}
}

func addSourceMapFunction(module *sourceMapHelperModule, fn *sourceMapHelperFunction) {
	if _, exists := module.functions[fn.name]; exists {
		module.functions[fn.name] = nil
		return
	}
	module.functions[fn.name] = fn
}

func parseSourceMapFunction(ts []Token, src []byte, nameAt, afterName int) (*sourceMapHelperFunction, int, bool) {
	open := afterName
	for open < len(ts) && ts[open].Text(src) != "(" && ts[open].Text(src) != ";" && ts[open].Text(src) != "{" {
		open++
	}
	if open >= len(ts) || ts[open].Text(src) != "(" {
		return nil, nameAt, false
	}
	close, ok := matchingSourceMapToken(ts, src, open, "(", ")")
	if !ok {
		return nil, nameAt, false
	}
	params, ok := sourceMapHelperParams(ts, src, open, close)
	if !ok || close+1 >= len(ts) || ts[close+1].Text(src) == ":" {
		return nil, close + 1, false
	}
	bodyOpen := close + 1
	for bodyOpen < len(ts) && ts[bodyOpen].Text(src) != "{" && ts[bodyOpen].Text(src) != ";" {
		bodyOpen++
	}
	if bodyOpen >= len(ts) || ts[bodyOpen].Text(src) != "{" {
		return nil, close + 1, false
	}
	bodyClose, ok := matchingSourceMapToken(ts, src, bodyOpen, "{", "}")
	if !ok {
		return nil, bodyOpen, false
	}
	return &sourceMapHelperFunction{
		name:      ts[nameAt].Text(src),
		params:    params,
		bodyStart: int(ts[bodyOpen].End),
		bodyEnd:   int(ts[bodyClose].Start),
	}, bodyClose + 1, true
}

func sourceMapArrowParams(ts []Token, src []byte, at int) (int, int, int, bool) {
	if at >= len(ts) {
		return 0, 0, at, false
	}
	if ts[at].Text(src) == "(" {
		close, ok := matchingSourceMapToken(ts, src, at, "(", ")")
		return at, close, close + 1, ok
	}
	if ts[at].Kind == TokIdent && sourceMapArrowAt(ts, src, at+1) {
		return at, at, at + 1, true
	}
	return 0, 0, at, false
}

func sourceMapArrowAt(ts []Token, src []byte, at int) bool {
	return at+1 < len(ts) && ts[at].Text(src) == "=" && ts[at+1].Text(src) == ">"
}

func sourceMapHelperParams(ts []Token, src []byte, open, close int) ([]string, bool) {
	if close == open+1 {
		return nil, true
	}
	var params []string
	start := open + 1
	depth := 0
	for i := start; i <= close; i++ {
		text := ""
		if i < close {
			text = ts[i].Text(src)
		}
		if i == close || text == "," && depth == 0 {
			segment := ts[start:i]
			if len(segment) == 0 || segment[0].Kind != TokIdent || segment[0].Text(src) == "this" {
				return nil, false
			}
			for j := 1; j < len(segment); j++ {
				if segment[j].Text(src) == "=" || segment[j].Text(src) == "..." {
					return nil, false
				}
			}
			params = append(params, segment[0].Text(src))
			start = i + 1
			continue
		}
		switch text {
		case "(", "{", "[", "<":
			depth++
		case ")", "}", "]", ">":
			if depth > 0 {
				depth--
			}
		}
	}
	if len(params) > 8 {
		return nil, false
	}
	return params, true
}

func sourceMapArrowBody(name string, params []string, ts []Token, src []byte, bodyAt int) (*sourceMapHelperFunction, int, bool) {
	if ts[bodyAt].Text(src) == "{" {
		close, ok := matchingSourceMapToken(ts, src, bodyAt, "{", "}")
		if !ok {
			return nil, bodyAt, false
		}
		return &sourceMapHelperFunction{name: name, params: params, bodyStart: int(ts[bodyAt].End), bodyEnd: int(ts[close].Start)}, close + 1, true
	}
	end := bodyAt
	depth := 0
	for ; end < len(ts); end++ {
		text := ts[end].Text(src)
		if depth == 0 && (text == ";" || text == ",") {
			break
		}
		switch text {
		case "(", "{", "[":
			depth++
		case ")", "}", "]":
			if depth == 0 {
				return nil, end, false
			}
			depth--
		}
	}
	if end == bodyAt {
		return nil, end, false
	}
	return &sourceMapHelperFunction{name: name, params: params, bodyStart: int(ts[bodyAt].Start), bodyEnd: int(ts[end-1].End)}, end, true
}

func parseSourceMapHelperBindings(module *sourceMapHelperModule) {
	ts, src := module.tokens, module.src
	for i := 0; i < len(ts); i++ {
		text := ts[i].Text(src)
		if text == "import" && i+1 < len(ts) && ts[i+1].Text(src) != "(" && ts[i+1].Text(src) != "." {
			end, specAt := sourceMapModuleSpecifier(ts, src, i+1)
			if specAt < 0 {
				continue
			}
			spec := ts[specAt].Value(src)
			bindingStart := i + 1
			if ts[bindingStart].Text(src) == "type" {
				bindingStart++
			}
			for _, binding := range sourceMapImportBindings(ts, src, bindingStart, specAt) {
				addSourceMapImport(module, binding.local, sourceMapHelperRef{spec: spec, export: binding.export})
			}
			i = end
			continue
		}
		if text != "export" || i+1 >= len(ts) {
			continue
		}
		if ts[i+1].Text(src) == "default" {
			if i+3 < len(ts) && ts[i+2].Text(src) == "function" && ts[i+3].Kind == TokIdent {
				addSourceMapExport(module, "default", sourceMapHelperExport{local: ts[i+3].Text(src)})
			} else if i+4 < len(ts) && ts[i+2].Text(src) == "async" && ts[i+3].Text(src) == "function" && ts[i+4].Kind == TokIdent {
				addSourceMapExport(module, "default", sourceMapHelperExport{local: ts[i+4].Text(src)})
			} else if i+2 < len(ts) && ts[i+2].Kind == TokIdent && ts[i+2].Text(src) != "function" && ts[i+2].Text(src) != "async" {
				addSourceMapExport(module, "default", sourceMapHelperExport{local: ts[i+2].Text(src)})
			}
			continue
		}
		at := i + 1
		if ts[at].Text(src) == "async" {
			at++
		}
		if at+1 < len(ts) && ts[at].Text(src) == "function" && ts[at+1].Kind == TokIdent {
			name := ts[at+1].Text(src)
			addSourceMapExport(module, name, sourceMapHelperExport{local: name})
			continue
		}
		if at+2 < len(ts) && (ts[at].Text(src) == "const" || ts[at].Text(src) == "let" || ts[at].Text(src) == "var") && ts[at+1].Kind == TokIdent {
			name := ts[at+1].Text(src)
			if module.functions[name] != nil {
				addSourceMapExport(module, name, sourceMapHelperExport{local: name})
			}
			continue
		}
		if ts[i+1].Text(src) != "{" {
			continue
		}
		close, ok := matchingSourceMapToken(ts, src, i+1, "{", "}")
		if !ok {
			continue
		}
		specAt := -1
		if close+2 < len(ts) && ts[close+1].Text(src) == "from" && ts[close+2].Kind == TokString {
			specAt = close + 2
		}
		for _, item := range sourceMapExportItems(ts, src, i+2, close) {
			if specAt >= 0 {
				addSourceMapExport(module, item.export, sourceMapHelperExport{ref: &sourceMapHelperRef{spec: ts[specAt].Value(src), export: item.local}})
			} else {
				addSourceMapExport(module, item.export, sourceMapHelperExport{local: item.local})
			}
		}
	}
}

func addSourceMapExport(module *sourceMapHelperModule, name string, item sourceMapHelperExport) {
	if previous, exists := module.exports[name]; exists && !previous.ambiguous {
		if previous.local != item.local || previous.ref == nil != (item.ref == nil) || previous.ref != nil && *previous.ref != *item.ref {
			module.exports[name] = sourceMapHelperExport{ambiguous: true}
		}
		return
	}
	module.exports[name] = item
}

type sourceMapBindingName struct{ local, export string }

func sourceMapModuleSpecifier(ts []Token, src []byte, at int) (int, int) {
	for i := at; i < len(ts) && i-at < 64; i++ {
		if ts[i].Kind == TokString {
			return i, i
		}
		if ts[i].Text(src) == ";" {
			break
		}
	}
	return -1, -1
}

func sourceMapImportBindings(ts []Token, src []byte, start, specAt int) []sourceMapBindingName {
	if start >= specAt {
		return nil
	}
	var out []sourceMapBindingName
	if ts[start].Kind == TokIdent {
		out = append(out, sourceMapBindingName{local: ts[start].Text(src), export: "default"})
	}
	for i := start; i < specAt; i++ {
		if ts[i].Text(src) != "{" {
			continue
		}
		close, ok := matchingSourceMapToken(ts, src, i, "{", "}")
		if !ok || close > specAt {
			continue
		}
		for _, item := range sourceMapExportItems(ts, src, i+1, close) {
			out = append(out, sourceMapBindingName{local: item.export, export: item.local})
		}
		break
	}
	return out
}

func sourceMapExportItems(ts []Token, src []byte, start, end int) []sourceMapBindingName {
	var out []sourceMapBindingName
	for i := start; i < end; {
		if ts[i].Text(src) == "," {
			i++
			continue
		}
		if ts[i].Kind != TokIdent {
			i++
			continue
		}
		local, exported := ts[i].Text(src), ts[i].Text(src)
		i++
		if i+1 < end && ts[i].Text(src) == "as" && ts[i+1].Kind == TokIdent {
			exported = ts[i+1].Text(src)
			i += 2
		}
		out = append(out, sourceMapBindingName{local: local, export: exported})
	}
	return out
}

func addSourceMapImport(module *sourceMapHelperModule, local string, ref sourceMapHelperRef) {
	if local == "" {
		return
	}
	if previous, exists := module.imports[local]; exists && previous != ref {
		delete(module.imports, local)
		module.imports[local] = sourceMapHelperRef{spec: "", export: ""}
		return
	}
	module.imports[local] = ref
}

func matchingSourceMapToken(ts []Token, src []byte, start int, open, close string) (int, bool) {
	depth := 0
	for i := start; i < len(ts); i++ {
		switch ts[i].Text(src) {
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return i, true
			}
		}
	}
	return 0, false
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
