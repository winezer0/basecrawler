package parse

import (
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/winezer0/basecrawler/base"
)

func sourceMapResolveImportedHelpers(moduleName string, src []byte, baseline []base.Request, opts Options, modules map[string]*sourceMapHelperModule, budget *sourceMapHelperBudget) []base.Request {
	if len(modules) == 0 || len(src) > maxSourceMapHelperSize || budget == nil {
		return nil
	}
	module := modules[sourceMapModuleName(moduleName)]
	if module == nil || module.ambiguous {
		return nil
	}
	return sourceMapResolveHelperCalls(module, src, 0, len(src), baseline, opts, modules, budget, nil)
}

func sourceMapResolveHelperCalls(module *sourceMapHelperModule, src []byte, start, end int, baseline []base.Request, opts Options, modules map[string]*sourceMapHelperModule, budget *sourceMapHelperBudget, stack map[string]bool) []base.Request {
	if module == nil || module.ambiguous || len(src) > maxSourceMapHelperSize || budget.calls >= maxSourceMapHelperCalls {
		return nil
	}
	calls := sourceMapHelperCalls(src, module.imports, start, end)
	var out []base.Request
	for _, call := range calls {
		if budget.calls >= maxSourceMapHelperCalls {
			break
		}
		ref, ok := module.imports[call.local]
		if !ok || ref.spec == "" {
			continue
		}
		_, target, fn, resolved := sourceMapResolveHelperExport(module.name, ref, modules, make(map[string]bool), 0)
		if !resolved {
			continue
		}
		for _, urlParamIndex := range sourceMapHelperNetworkParameters(target, fn, modules) {
			if budget.calls >= maxSourceMapHelperCalls || urlParamIndex >= len(call.args) {
				break
			}
			probe := sourceMapHelperProbe(src, call, urlParamIndex, baseline, opts, module.imports)
			if len(probe) == 0 {
				continue
			}
			budget.calls++
			for _, candidate := range probe {
				out = append(out, sourceMapResolveHelperTarget(module.name, ref, call.args, urlParamIndex, candidate, opts, modules, budget, stack)...)
			}
		}
	}
	return out
}

func sourceMapHelperCalls(src []byte, imports map[string]sourceMapHelperRef, start, end int) []sourceMapHelperCall {
	ts := literalTokens(src)
	var out []sourceMapHelperCall
	for i := 0; i < len(ts) && len(out) < 128; i++ {
		if int(ts[i].Start) < start || int(ts[i].End) > end || ts[i].Kind != TokIdent {
			continue
		}
		local := ts[i].Text(src)
		if ref, ok := imports[local]; !ok || ref.spec == "" {
			continue
		}
		open := i + 1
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
				continue
			}
		}
		if open >= len(ts) || ts[open].Text(src) != "(" {
			continue
		}
		close, ok := matchingSourceMapToken(ts, src, open, "(", ")")
		if !ok {
			continue
		}
		args, ranges := sourceMapCallArguments(ts, src, open, close)
		out = append(out, sourceMapHelperCall{local: local, start: int(ts[i].Start), callEnd: int(ts[close].End), args: args, argRanges: ranges})
		i = close
	}
	return out
}

func sourceMapCallArguments(ts []Token, src []byte, open, close int) ([]string, [][2]int) {
	var args []string
	var ranges [][2]int
	start, depth := open+1, 0
	for i := open + 1; i <= close; i++ {
		text := ""
		if i < close {
			text = ts[i].Text(src)
		}
		if i == close || text == "," && depth == 0 {
			if i > start {
				lo, hi := int(ts[start].Start), int(ts[i-1].End)
				args = append(args, string(src[lo:hi]))
				ranges = append(ranges, [2]int{lo, hi})
			} else if i == close && i == open+1 {
				return nil, nil
			} else if i == close {
				args = append(args, "")
				ranges = append(ranges, [2]int{int(ts[i].Start), int(ts[i].Start)})
			}
			start = i + 1
			continue
		}
		switch text {
		case "(", "{", "[":
			depth++
		case ")", "}", "]":
			if depth > 0 {
				depth--
			}
		}
	}
	return args, ranges
}

func sourceMapHelperProbe(src []byte, call sourceMapHelperCall, urlParamIndex int, baseline []base.Request, opts Options, imports map[string]sourceMapHelperRef) []base.Request {
	if urlParamIndex < 0 || urlParamIndex >= len(call.args) || strings.TrimSpace(call.args[urlParamIndex]) == "" || call.callEnd <= call.start {
		return nil
	}
	sink := ""
	for _, candidate := range []string{"fetch", "$fetch", "ofetch", "useFetch", "sendBeacon", "request"} {
		if _, imported := imports[candidate]; !imported {
			sink = candidate
			break
		}
	}
	if sink == "" {
		return nil
	}
	probeSrc := make([]byte, 0, len(src)+len(sink)+len(call.args[urlParamIndex])+2-(call.callEnd-call.start))
	probeSrc = append(probeSrc, src[:call.start]...)
	probeSrc = append(probeSrc, sink...)
	probeSrc = append(probeSrc, '(')
	probeSrc = append(probeSrc, call.args[urlParamIndex]...)
	probeSrc = append(probeSrc, ')')
	probeSrc = append(probeSrc, src[call.callEnd:]...)
	probeOpts := opts
	probeOpts.Limits = nil
	probed := FromJS(string(probeSrc), probeOpts)
	newCalls := sourceMapNewRequestCalls(baseline, probed)
	if len(newCalls) > 0 {
		return newCalls
	}
	for _, candidate := range probed {
		if candidate.Evidence != "request-call" {
			continue
		}
		for _, clue := range baseline {
			if clue.Evidence == "call-candidate" && sourceMapSameShape(candidate.Raw, clue.Raw) {
				newCalls = append(newCalls, candidate)
				break
			}
		}
	}
	return newCalls
}

func sourceMapNewRequestCalls(before, after []base.Request) []base.Request {
	seen := make(map[string]int, len(before))
	for _, req := range before {
		if req.Evidence == "request-call" {
			seen[sourceMapHelperRequestKey(req)]++
		}
	}
	var out []base.Request
	for _, req := range after {
		if req.Evidence != "request-call" {
			continue
		}
		key := sourceMapHelperRequestKey(req)
		if seen[key] > 0 {
			seen[key]--
			continue
		}
		out = append(out, req)
	}
	return out
}

func sourceMapHelperRequestKey(req base.Request) string {
	return req.Raw + "\x00" + req.Method + "\x00" + strings.Join(req.Params, "\x00") + "\x00" + strings.Join(req.JSONBodyParams, "\x00") + "\x00" + req.Kind
}

func sourceMapResolveHelperTarget(from string, ref sourceMapHelperRef, args []string, urlParamIndex int, candidate base.Request, opts Options, modules map[string]*sourceMapHelperModule, budget *sourceMapHelperBudget, stack map[string]bool) []base.Request {
	if stack == nil {
		stack = make(map[string]bool)
	}
	if len(stack) >= maxSourceMapHelperDepth || budget.calls >= maxSourceMapHelperCalls {
		return nil
	}
	targetName, target, fn, ok := sourceMapResolveHelperExport(from, ref, modules, make(map[string]bool), 0)
	if !ok || fn == nil || urlParamIndex < 0 || urlParamIndex >= len(fn.params) || candidate.Raw == "" {
		return nil
	}
	if !sourceMapHelperParameterReachesNetwork(target, fn, urlParamIndex, modules, make(map[string]bool)) {
		return nil
	}
	key := targetName + "\x00" + fn.name
	if stack[key] {
		return nil
	}
	stack[key] = true
	defer delete(stack, key)

	baseOpts := opts
	baseOpts.Limits = nil
	baseline := FromJS(string(target.src), baseOpts)
	urlOnly, replaced := sourceMapSubstituteHelper(target, fn, args, urlParamIndex, candidate, true)
	if !replaced {
		return nil
	}
	urlRequests := FromJS(string(urlOnly), baseOpts)
	proof := sourceMapNewRequestCalls(baseline, urlRequests)
	allParams, _ := sourceMapSubstituteHelper(target, fn, args, urlParamIndex, candidate, false)
	resolved := FromJS(string(allParams), baseOpts)
	newRequests := sourceMapNewRequestCalls(baseline, resolved)
	clientContext := target.clientMap
	if clientContext != nil {
		copy := *clientContext
		copy.src = allParams
		copy.tokens = literalTokens(allParams)
		clientContext = &copy
	}
	var out []base.Request
	for _, req := range newRequests {
		if sourceMapHelperMatchesProof(req, proof) {
			out = append(out, bindMapClient(req, clientContext)...)
		}
	}
	for i := range out {
		if candidate.Confidence == "template" && out[i].Confidence == "" {
			out[i].Confidence = "template"
		}
	}

	transformedModule := *target
	transformedModule.src = allParams
	transformedModule.tokens = literalTokens(allParams)
	transformedModule.imports = target.imports
	transformedFn := findSourceMapHelperFunction(transformedModule.tokens, transformedModule.src, fn.name)
	if transformedFn != nil {
		out = append(out, sourceMapResolveHelperCalls(&transformedModule, allParams, transformedFn.bodyStart, transformedFn.bodyEnd, resolved, baseOpts, modules, budget, stack)...)
	}
	return out
}

func sourceMapHelperMatchesProof(req base.Request, proof []base.Request) bool {
	for _, verified := range proof {
		if !sourceMapSameShape(req.Raw, verified.Raw) {
			continue
		}
		if req.Method == verified.Method || req.Method == "" || verified.Method == "" {
			return true
		}
	}
	return false
}

func sourceMapSubstituteHelper(module *sourceMapHelperModule, fn *sourceMapHelperFunction, args []string, urlParamIndex int, candidate base.Request, urlOnly bool) ([]byte, bool) {
	if module == nil || fn == nil || fn.bodyStart < 0 || fn.bodyEnd > len(module.src) || fn.bodyStart > fn.bodyEnd {
		return nil, false
	}
	ts, src := module.tokens, module.src
	type replacement struct {
		start, end int
		value      string
	}
	var replacements []replacement
	urlReplaced := false
	for paramIndex, name := range fn.params {
		if urlOnly && paramIndex != urlParamIndex {
			continue
		}
		var value string
		switch {
		case paramIndex == urlParamIndex:
			value = strconv.Quote(candidate.Raw)
		case paramIndex < len(args) && sourceMapSafeArgument(args[paramIndex]):
			value = args[paramIndex]
		default:
			continue
		}
		for i, token := range ts {
			if int(token.Start) < fn.bodyStart || int(token.End) > fn.bodyEnd || token.Kind != TokIdent || token.Text(src) != name {
				continue
			}
			if sourceMapUnsafeHelperUse(ts, src, i) {
				return nil, false
			}
			replacements = append(replacements, replacement{start: int(token.Start), end: int(token.End), value: value})
			if paramIndex == urlParamIndex {
				urlReplaced = true
			}
		}
	}
	if !urlReplaced {
		return nil, false
	}
	if len(replacements) == 0 {
		return nil, false
	}
	sort.Slice(replacements, func(i, j int) bool { return replacements[i].start < replacements[j].start })
	var out strings.Builder
	out.Grow(len(src) + len(replacements)*16)
	position := 0
	for _, item := range replacements {
		if item.start < position {
			continue
		}
		out.Write(src[position:item.start])
		out.WriteString(item.value)
		position = item.end
	}
	out.Write(src[position:])
	return []byte(out.String()), true
}

func sourceMapSafeArgument(raw string) bool {
	raw = strings.TrimSpace(raw)
	return raw != "" && len(raw) <= 4096 && !strings.ContainsAny(raw, ";\r\n")
}

func sourceMapUnsafeHelperUse(ts []Token, src []byte, at int) bool {
	previous, next := "", ""
	if at > 0 {
		previous = ts[at-1].Text(src)
	}
	if at+1 < len(ts) {
		next = ts[at+1].Text(src)
	}
	if previous == "." || next == ":" || next == "=" || next == "+" && at+2 < len(ts) && ts[at+2].Text(src) == "=" {
		return true
	}
	if (previous == "{" || previous == ",") && (next == "," || next == "}") {
		return true
	}
	if previous == "let" || previous == "const" || previous == "var" || previous == "class" || previous == "function" || previous == "catch" {
		return true
	}
	if (previous == "(" || previous == ",") && (next == ")" || next == ",") {
		open := at - 1
		for open >= 0 && ts[open].Text(src) != "(" {
			open--
		}
		if open >= 0 {
			close, ok := matchingSourceMapToken(ts, src, open, "(", ")")
			if ok && sourceMapArrowAt(ts, src, close+1) {
				return true
			}
			for i := open - 1; i >= 0 && open-i < 3; i-- {
				if ts[i].Text(src) == "function" {
					return true
				}
			}
		}
	}
	return false
}

func sourceMapResolveHelperExport(from string, ref sourceMapHelperRef, modules map[string]*sourceMapHelperModule, visited map[string]bool, depth int) (string, *sourceMapHelperModule, *sourceMapHelperFunction, bool) {
	if depth >= maxSourceMapHelperDepth || !strings.HasPrefix(ref.spec, ".") {
		return "", nil, nil, false
	}
	name, ok := sourceMapResolveHelperModule(from, ref.spec, modules)
	if !ok || visited[name+"\x00"+ref.export] {
		return "", nil, nil, false
	}
	module := modules[name]
	if module == nil || module.ambiguous {
		return "", nil, nil, false
	}
	visited[name+"\x00"+ref.export] = true
	exported, exists := module.exports[ref.export]
	if !exists || exported.ambiguous {
		return "", nil, nil, false
	}
	if exported.ref != nil {
		return sourceMapResolveHelperExport(name, *exported.ref, modules, visited, depth+1)
	}
	fn := module.functions[exported.local]
	if fn != nil {
		return name, module, fn, true
	}
	if imported, exists := module.imports[exported.local]; exists {
		return sourceMapResolveHelperExport(name, imported, modules, visited, depth+1)
	}
	return "", nil, nil, false
}

func sourceMapResolveHelperModule(from, spec string, modules map[string]*sourceMapHelperModule) (string, bool) {
	if !strings.HasPrefix(spec, ".") || strings.ContainsAny(spec, "?#") {
		return "", false
	}
	base := path.Clean(path.Join(path.Dir(from), strings.ReplaceAll(spec, `\`, "/")))
	var matches []string
	for name := range modules {
		if name == base || strings.TrimSuffix(name, path.Ext(name)) == base || strings.HasPrefix(name, strings.TrimRight(base, "/")+"/index.") {
			matches = append(matches, name)
		}
	}
	if len(matches) != 1 {
		return "", false
	}
	return matches[0], true
}

func findSourceMapHelperFunction(ts []Token, src []byte, name string) *sourceMapHelperFunction {
	temporary := &sourceMapHelperModule{src: src, tokens: ts, functions: make(map[string]*sourceMapHelperFunction)}
	parseSourceMapHelperFunctions(temporary)
	return temporary.functions[name]
}
