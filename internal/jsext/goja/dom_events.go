package goja

import (
	"fmt"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/unistring"

	"github.com/winezer0/basecrawler/internal/jsext"
)

// DOMEventTarget is a bounded snapshot, not a live or invented DOM element.
type DOMEventTarget struct {
	Attributes map[string]string
	Leaf       bool
}

// DOMEventContext supplies document-owned evidence to pure static analysis.
type DOMEventContext struct {
	PathnameURL string
	Select      func(string) []DOMEventTarget
}

const maxDOMEventTargets = 64
const maxDOMEventRequests = 128

type domEventAnalysis struct {
	e            *extractor
	context      DOMEventContext
	ready        map[*ast.FunctionLiteral]bool
	funcs        []*ast.FunctionLiteral
	work         int
	out          []jsext.Request
	limited      bool
	pathnameSafe *bool
	bindings     int
}

// ExtractDOMEvents resolves bounded GET contracts from direct jQuery click
// bindings and existing element attributes. Every result remains conditional;
// neither registering a handler nor resolving its inputs proves execution.
func ExtractDOMEvents(src []byte, context DOMEventContext) ([]jsext.Request, error) {
	if context.Select == nil || len(src) == 0 {
		return nil, nil
	}
	if len(src) > 128<<10 {
		return nil, &AnalysisError{Kind: "dom_event_limit", Err: fmt.Errorf("DOM event source exceeds budget")}
	}
	if !strings.Contains(string(src), ".click") && !strings.Contains(string(src), ".on") {
		return nil, nil
	}
	program, _, lowered, err := parseStaticSource(src)
	if err != nil || lowered || program == nil {
		return nil, err // Do not repair syntax or change lexical ownership here.
	}
	nodes := 0
	walk(program, func(any) { nodes++ })
	if nodes > 16384 {
		return nil, &AnalysisError{Kind: "dom_event_limit", Err: fmt.Errorf("DOM event AST exceeds budget")}
	}
	e := &extractor{program: program}
	e.collectParameterScopes(program)
	e.collectLexicalBindings(program)
	e.collectDeadBranches(program)
	if !e.jqueryDefaultsSafe() {
		return nil, nil
	}
	a := &domEventAnalysis{e: e, context: context, ready: map[*ast.FunctionLiteral]bool{}, work: 16384}
	walk(program, func(n any) {
		if fn, ok := n.(*ast.FunctionLiteral); ok {
			a.funcs = append(a.funcs, fn)
		}
		if call, ok := n.(*ast.CallExpression); ok {
			a.rememberReady(call)
		}
	})
	e.walkStatic(program, func(n any) {
		call, ok := n.(*ast.CallExpression)
		if !ok || a.work <= 0 || len(a.out) >= maxDOMEventRequests || !a.registrationReachable(call) {
			return
		}
		selector, fn := a.clickBinding(call)
		if fn == nil {
			return
		}
		if a.bindings >= 32 {
			a.limited = true
			return
		}
		a.bindings++
		targets := context.Select(selector)
		if len(targets) > maxDOMEventTargets {
			a.limited = true
			return
		}
		for _, target := range targets {
			flow := a.newFlow(fn, target)
			if flow != nil {
				flow.run(fn, 0)
			}
		}
	})
	if a.work <= 0 || len(a.out) >= maxDOMEventRequests || a.limited {
		return jsext.Dedup(a.out), &AnalysisError{Kind: "dom_event_limit", Err: fmt.Errorf("DOM event extraction budget reached")}
	}
	return jsext.Dedup(a.out), nil
}

func jqueryName(expr ast.Expression) string {
	if id, ok := expr.(*ast.Identifier); ok && (id.Name.String() == "$" || id.Name.String() == "jQuery") {
		return id.Name.String()
	}
	return ""
}

func (a *domEventAnalysis) jqueryCall(expr ast.Expression) *ast.CallExpression {
	call, ok := expr.(*ast.CallExpression)
	if !ok || jqueryName(call.Callee) == "" || a.e.lexicalBindingAt(jqueryName(call.Callee), int(call.Idx0())) != nil {
		return nil
	}
	return call
}

func (a *domEventAnalysis) rememberReady(call *ast.CallExpression) {
	var callback ast.Expression
	if a.jqueryCall(call) != nil && len(call.ArgumentList) == 1 {
		callback = call.ArgumentList[0]
	} else if dot, ok := call.Callee.(*ast.DotExpression); ok && dot.Identifier.Name.String() == "ready" && len(call.ArgumentList) == 1 {
		wrapped := a.jqueryCall(dot.Left)
		if wrapped == nil || len(wrapped.ArgumentList) != 1 || expressionPath(wrapped.ArgumentList[0]) != "document" || a.e.lexicalBindingAt("document", int(call.Idx0())) != nil {
			return
		}
		callback = call.ArgumentList[0]
	}
	if fn, ok := callback.(*ast.FunctionLiteral); ok && !fn.Async && !fn.Generator {
		a.ready[fn] = true
	}
}

func (a *domEventAnalysis) registrationReachable(call *ast.CallExpression) bool {
	index := int(call.Idx0())
	for _, r := range a.e.conditionalRanges {
		if r.start <= index && index < r.end {
			return false
		}
	}
	for _, fn := range a.funcs {
		if fn.Body.Idx0() <= call.Idx0() && call.Idx0() < fn.Body.Idx1() && !a.ready[fn] {
			return false // Merely declaring a function does not bind its handlers.
		}
	}
	for _, guard := range a.e.indexLocalRequests().guards {
		if guard.Idx0() <= call.Idx0() && call.Idx0() < guard.Idx1() {
			return false
		}
	}
	for _, statement := range a.e.indexLocalRequests().lists[a.e.lexicalScopeAt(index)] {
		if statement.Idx0() >= call.Idx0() {
			break
		}
		switch statement.(type) {
		case *ast.ReturnStatement, *ast.ThrowStatement, *ast.IfStatement, *ast.ForStatement, *ast.ForInStatement, *ast.ForOfStatement, *ast.WhileStatement, *ast.DoWhileStatement, *ast.TryStatement, *ast.SwitchStatement:
			return false
		}
	}
	return true
}

func (a *domEventAnalysis) clickBinding(call *ast.CallExpression) (string, *ast.FunctionLiteral) {
	dot, ok := call.Callee.(*ast.DotExpression)
	if !ok {
		return "", nil
	}
	wrapped := a.jqueryCall(dot.Left)
	if wrapped == nil || len(wrapped.ArgumentList) != 1 {
		return "", nil
	}
	selector, ok := wrapped.ArgumentList[0].(*ast.StringLiteral)
	if !ok || len(selector.Value.String()) > 128 {
		return "", nil
	}
	var callback ast.Expression
	switch dot.Identifier.Name.String() {
	case "click":
		if len(call.ArgumentList) == 1 {
			callback = call.ArgumentList[0]
		}
	case "on":
		if len(call.ArgumentList) == 2 {
			if event, ok := call.ArgumentList[0].(*ast.StringLiteral); ok && event.Value.String() == "click" {
				callback = call.ArgumentList[1]
			}
		}
	}
	fn, _ := callback.(*ast.FunctionLiteral)
	return selector.Value.String(), fn
}

func domString(value string) ast.Expression {
	return &ast.StringLiteral{Value: unistring.NewFromString(value)}
}

func (a *domEventAnalysis) request(call *ast.CallExpression, values map[*lexicalBinding]ast.Expression) {
	obj, name := calleeOf(call.Callee)
	if obj != "$" && obj != "jQuery" || a.e.lexicalBindingAt(obj, int(call.Idx0())) != nil || len(call.ArgumentList) == 0 {
		return
	}
	var input ast.Expression
	switch strings.ToLower(name) {
	case "get", "getjson":
		input = call.ArgumentList[0]
	case "ajax":
		if len(call.ArgumentList) != 1 || !a.e.jqueryAjaxMethodKnown(call) || a.e.methodOf(obj, name, call.ArgumentList) != "GET" {
			return
		}
		options, ok := call.ArgumentList[0].(*ast.ObjectLiteral)
		if !ok {
			return
		}
		seen := map[string]bool{}
		for _, property := range options.Value {
			p, ok := property.(*ast.PropertyKeyed)
			if !ok || p.Computed || p.Kind != ast.PropertyKindValue || seen[keyName(p.Key)] {
				return
			}
			seen[keyName(p.Key)] = true
			switch keyName(p.Key) {
			case "url", "method", "type", "data", "dataType", "processData", "success", "error", "complete", "headers":
			default:
				return // Hooks, custom transports and encodings need their own proof.
			}
		}
		if headers, ok := a.e.objField(options, "headers").(*ast.ObjectLiteral); ok {
			if len(a.e.headersForCall(call)) != len(headers.Value) {
				return
			}
		} else if a.e.objField(options, "headers") != nil {
			return
		}
		input = a.e.objField(options, "url")
	default:
		return
	}
	raw, known := a.e.eval(input)
	if !known && expressionPath(input) == "document.location.pathname" && a.e.lexicalBindingAt("document", int(input.Idx0())) == nil && a.stablePathname() {
		raw, known = a.context.PathnameURL, a.context.PathnameURL != ""
	}
	if !known || raw == "" {
		return
	}
	resolved := a.e.jqueryQueryURL(call, raw, "GET", values)
	if a.e.jqueryData(call) != nil && resolved == raw {
		return // Never drop unresolved data and send the bare handler instead.
	}
	if len(a.out) < maxDOMEventRequests {
		a.out = append(a.out, jsext.Request{URL: resolved, Method: "GET", Confidence: "clue", Conditional: true,
			Evidence: jsext.EvidenceCall, QueryParams: a.e.objKeys(a.e.jqueryData(call)), Headers: a.e.headersForCall(call)})
	}
}

func (a *domEventAnalysis) stablePathname() bool {
	if a.pathnameSafe != nil {
		return *a.pathnameSafe
	}
	safe := true
	walk(a.e.program, func(n any) {
		if assignment, ok := n.(*ast.AssignExpression); ok {
			path := expressionPath(assignment.Left)
			for _, root := range []string{"location", "document.location", "window.location"} {
				if (path == root || strings.HasPrefix(path, root+".")) && path != root+".hash" {
					safe = false
				}
			}
		}
		if call, ok := n.(*ast.CallExpression); ok {
			object, name := calleeOf(call.Callee)
			if (object == "location" || object == "document.location" || object == "window.location") && (name == "assign" || name == "replace" || name == "reload") {
				safe = false
			}
		}
	})
	a.pathnameSafe = &safe
	return safe
}
