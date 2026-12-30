package parse

import (
	"sort"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
)

const (
	maxWebpackPageScripts = 32
	maxWebpackPageBytes   = 8 << 20
)

type webpackDeferredRuntime struct {
	path     string
	filename chunkExpr
}

type webpackDeferredScript struct {
	runtimes map[string][]webpackDeferredRuntime
	callers  map[string]map[string]bool
}

// ParseWebpackDeferred links complete, ordered classic defer scripts from one
// document. The caller must establish document ownership, response completeness
// and execution order. Results retain the runtime's input index for URL bases.
// Sources and ASTs are temporary; only bounded filename and ID evidence survives
// each individual analysis. No JavaScript is executed or transformed here.
func ParseWebpackDeferred(scripts [][]byte) []BundleResult {
	out := make([]BundleResult, len(scripts))
	total := 0
	for _, body := range scripts {
		total += len(body)
	}
	if len(scripts) > maxWebpackPageScripts || total > maxWebpackPageBytes {
		for i := range out {
			out[i].Truncated = true
		}
		return out
	}
	evidence := make([]webpackDeferredScript, 0, len(scripts))
	for i, body := range scripts {
		e, valid, limited := webpackDeferredEvidence(body)
		if !valid {
			out[i].Truncated = limited
			return out // An unanalysed script can replace a registration global.
		}
		evidence = append(evidence, e)
	}
	owners := map[string][]int{}
	for i, e := range evidence {
		for key, runtimes := range e.runtimes {
			for range runtimes {
				owners[key] = append(owners[key], i)
			}
		}
	}
	keys := make([]string, 0, len(owners))
	for key := range owners {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		indices := owners[key]
		if len(indices) != 1 {
			continue
		}
		i := indices[0]
		runtime := evidence[i].runtimes[key][0]
		ids := map[string]bool{}
		for j := i + 1; j < len(evidence); j++ {
			for id := range evidence[j].callers[key] {
				ids[id] = true
			}
		}
		if len(ids) > 256 {
			out[i].Truncated = true
			ordered := make([]string, 0, len(ids))
			for id := range ids {
				ordered = append(ordered, id)
			}
			sort.Strings(ordered)
			ids = map[string]bool{}
			for _, id := range ordered[:256] {
				ids[id] = true
			}
		}
		expr := runtime.filename
		expr.keys = ids
		for _, ch := range expr.render(runtime.path) {
			if strings.HasSuffix(ch.Path, ".js") || strings.HasSuffix(ch.Path, ".mjs") {
				if len(out[i].Chunks) >= 256 {
					out[i].Truncated = true
					break
				}
				ch.Source = "webpack.deferred-id"
				out[i].Chunks = append(out[i].Chunks, ch)
			}
		}
		sort.Slice(out[i].Chunks, func(a, b int) bool { return out[i].Chunks[a].Path < out[i].Chunks[b].Path })
	}
	return out
}

func webpackDeferredEvidence(body []byte) (webpackDeferredScript, bool, bool) {
	e := webpackDeferredScript{runtimes: map[string][]webpackDeferredRuntime{}, callers: map[string]map[string]bool{}}
	if len(body) > 2<<20 {
		return e, false, true
	}
	// Eval carriers change lexical ownership, even when a deobfuscator could
	// recover their text. They are deliberately outside this association path.
	program, err := parser.ParseFile(nil, "", body, 0)
	if err != nil {
		return e, false, false
	}
	nodes, valid, limited := webpackNodes(program)
	if !valid {
		return e, false, limited
	}
	tl := lexAll(body)
	var templates []webpackLiteralTemplate
	for i := 2; i+2 < len(tl.toks); i++ {
		if !tl.identIs(i, "u") || !tl.is(i-1, ".") || !tl.is(i+1, "=") || tl.kind(i-2) != TokIdent {
			continue
		}
		start, end := tl.rhsRange(i + 1)
		if expr, ok := tl.parseWebpackFilenameExpr(start, end); ok {
			templates = append(templates, webpackLiteralTemplate{start: int(tl.toks[i-2].Start), expression: expr})
		}
	}
	bindings, valid := tl.webpackBindings(nodes, templates)
	if !valid || tl.truncated {
		return e, false, tl.truncated
	}
	proofs := webpackLoaders(nodes)
	context := newWebpackRegistryContext(nodes)
	if len(context.registries) > 32 {
		return e, false, true
	}
	if !context.valid {
		return e, false, false
	}
	consumed := map[string]int{}
	runtimeCount := 0
	for binding := range bindings {
		if !webpackUsableRuntime(binding, proofs[binding]) {
			continue
		}
		runtimeCount++
		if runtimeCount > 32 {
			return e, false, true
		}
		for _, key := range context.runtimeKeys(binding) {
			e.runtimes[key] = append(e.runtimes[key], webpackDeferredRuntime{binding.paths[0], binding.templates[0]})
			consumed[key]++
		}
	}
	for _, item := range nodes {
		call, ok := item.node.(*ast.CallExpression)
		if !ok {
			continue
		}
		key, payload := context.registration(call, item.scope)
		if key == "" {
			continue
		}
		consumed[key]++
		ids, ok := context.factoryIDs(payload)
		if !ok {
			return e, false, context.limited
		}
		if e.callers[key] == nil {
			e.callers[key] = map[string]bool{}
		}
		for id := range ids {
			e.callers[key][id] = true
		}
	}
	for _, item := range nodes {
		if a, ok := item.node.(*ast.AssignExpression); ok {
			if key := webpackRegistryInit(a, item.scope); key != "" {
				consumed[key]--
			}
		}
	}
	for _, count := range consumed {
		if count != 0 {
			return e, false, false
		}
	}
	// Empty or unrelated scripts are not evidence of an unchanged registry.
	return e, len(e.runtimes)+len(e.callers) > 0, false
}
