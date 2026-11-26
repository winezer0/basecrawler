package parse

import (
	"strings"

	"github.com/winezer0/basecrawler/internal/jsext"
)

func sourceMapHelperNetworkParameters(module *sourceMapHelperModule, fn *sourceMapHelperFunction, modules map[string]*sourceMapHelperModule) []int {
	if fn == nil {
		return nil
	}
	var indexes []int
	for index := range fn.params {
		if sourceMapHelperParameterReachesNetwork(module, fn, index, modules, make(map[string]bool)) {
			indexes = append(indexes, index)
		}
	}
	return indexes
}

func sourceMapHelperParameterReachesNetwork(module *sourceMapHelperModule, fn *sourceMapHelperFunction, paramIndex int, modules map[string]*sourceMapHelperModule, visited map[string]bool) bool {
	if module == nil || fn == nil || paramIndex < 0 || paramIndex >= len(fn.params) || len(visited) >= maxSourceMapHelperDepth {
		return false
	}
	key := module.name + "\x00" + fn.name + "\x00" + fn.params[paramIndex]
	if visited[key] {
		return false
	}
	visited[key] = true
	defer delete(visited, key)

	aliases := sourceMapHelperAliases(module, fn, fn.params[paramIndex])
	ts, src := module.tokens, module.src
	for i, token := range ts {
		if int(token.Start) < fn.bodyStart || int(token.End) > fn.bodyEnd || token.Kind != TokIdent {
			continue
		}
		open, close, ok := sourceMapHelperCallBounds(ts, src, i)
		if !ok {
			continue
		}
		args, _ := sourceMapCallArguments(ts, src, open, close)
		name := token.Text(src)
		if urlIndex, sink := sourceMapHelperSinkURLArgument(ts, src, i, args, module); sink && urlIndex < len(args) && sourceMapArgumentHasAlias(args[urlIndex], aliases) {
			return true
		}

		child, childModule, ok := sourceMapHelperCalledFunction(module, name, modules, make(map[string]bool))
		if !ok || child == nil || childModule == nil {
			continue
		}
		for childParam := range child.params {
			if childParam < len(args) && sourceMapArgumentHasAlias(args[childParam], aliases) &&
				sourceMapHelperParameterReachesNetwork(childModule, child, childParam, modules, visited) {
				return true
			}
		}
	}
	return false
}

func sourceMapHelperAliases(module *sourceMapHelperModule, fn *sourceMapHelperFunction, param string) map[string]bool {
	aliases := map[string]bool{param: true}
	ts, src := module.tokens, module.src
	for pass := 0; pass < 4; pass++ {
		changed := false
		for i := 0; i+3 < len(ts); i++ {
			if int(ts[i].Start) < fn.bodyStart || int(ts[i+3].End) > fn.bodyEnd {
				continue
			}
			if ts[i].Text(src) != "const" && ts[i].Text(src) != "let" && ts[i].Text(src) != "var" ||
				ts[i+1].Kind != TokIdent || ts[i+2].Text(src) != "=" || ts[i+3].Kind != TokIdent {
				continue
			}
			alias, source := ts[i+1].Text(src), ts[i+3].Text(src)
			if aliases[source] && !aliases[alias] {
				aliases[alias] = true
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return aliases
}

func sourceMapHelperCalledFunction(module *sourceMapHelperModule, name string, modules map[string]*sourceMapHelperModule, visited map[string]bool) (*sourceMapHelperFunction, *sourceMapHelperModule, bool) {
	if ref, imported := module.imports[name]; imported && ref.spec != "" {
		_, target, fn, ok := sourceMapResolveHelperExport(module.name, ref, modules, visited, 0)
		return fn, target, ok
	}
	fn := module.functions[name]
	return fn, module, fn != nil
}

func sourceMapHelperCallBounds(ts []Token, src []byte, at int) (int, int, bool) {
	open := at + 1
	if open < len(ts) && ts[open].Text(src) == "<" {
		depth := 1
		for open++; open < len(ts) && depth > 0; open++ {
			switch ts[open].Text(src) {
			case "<":
				depth++
			case ">":
				depth--
			}
		}
		if depth != 0 {
			return 0, 0, false
		}
	}
	if open >= len(ts) || ts[open].Text(src) != "(" {
		return 0, 0, false
	}
	close, ok := matchingSourceMapToken(ts, src, open, "(", ")")
	return open, close, ok
}

func sourceMapHelperSinkURLArgument(ts []Token, src []byte, at int, args []string, module *sourceMapHelperModule) (int, bool) {
	name := strings.ToLower(ts[at].Text(src))
	object := ""
	if at >= 2 && ts[at-1].Text(src) == "." && ts[at-2].Kind == TokIdent {
		object = strings.ToLower(ts[at-2].Text(src))
	}
	if name == "open" && len(args) > 1 && sourceMapLiteralHTTPVerb(args[0]) && object != "window" && object != "globalthis" && object != "location" {
		return 1, true
	}
	if jsext.IsCommonRequestFunction(name) {
		switch name {
		case "ajax", "getjson", "request":
			if object != "" && !sourceMapHelperHTTPClient(object, module) {
				return 0, false
			}
		case "sendbeacon":
			if object != "" && object != "navigator" {
				return 0, false
			}
		}
		return 0, len(args) > 0
	}
	if jsext.IsHTTPVerb(name) && sourceMapHelperHTTPClient(object, module) && len(args) > 0 {
		return 0, true
	}
	return 0, false
}

func sourceMapHelperHTTPClient(name string, module *sourceMapHelperModule) bool {
	if module != nil && module.clients[name] {
		return true
	}
	switch name {
	case "axios", "$", "jquery", "http":
		return true
	default:
		return false
	}
}

func sourceMapLiteralHTTPVerb(raw string) bool {
	tokens := literalTokens([]byte(strings.TrimSpace(raw)))
	return len(tokens) == 1 && tokens[0].Kind == TokString && jsext.IsHTTPVerb(tokens[0].Value([]byte(strings.TrimSpace(raw))))
}

func sourceMapArgumentHasAlias(raw string, aliases map[string]bool) bool {
	for _, token := range literalTokens([]byte(raw)) {
		if token.Kind == TokIdent && aliases[token.Text([]byte(raw))] {
			return true
		}
	}
	return false
}
