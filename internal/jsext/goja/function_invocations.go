package goja

import (
	"fmt"
	"sort"

	"github.com/dop251/goja/ast"
)

const invocationMaxFunctions = 256
const invocationMaxCalls = 2048
const invocationMaxWork = 1 << 18

type invocationFunction struct {
	start, end int
	simple     bool
	reached    bool
}

// collectFunctionInvocations distinguishes declarations from direct invocation
// evidence. It does not execute code or prove runtime success. Unknown aliases,
// methods, arguments and callbacks keep conditional request evidence.
func (e *extractor) collectFunctionInvocations(root ast.Node) error {
	defer e.mergeFunctionRanges()
	var functions []invocationFunction
	var calls []*ast.CallExpression
	indices := map[ast.Node]int{}
	hoisted := map[ast.Node]bool{}
	limited := false
	walk(root, func(value any) {
		if limited {
			return
		}
		if declaration, ok := value.(*ast.FunctionDeclaration); ok {
			hoisted[declaration.Function] = true
		}
		var node ast.Node
		var params *ast.ParameterList
		simple := false
		switch value := value.(type) {
		case *ast.FunctionLiteral:
			node, params, simple = value, value.ParameterList, !value.Async && !value.Generator
		case *ast.ArrowFunctionLiteral:
			node, params, simple = value, value.ParameterList, !value.Async
		case *ast.CallExpression:
			if len(calls) >= invocationMaxCalls {
				limited = true
				return
			}
			calls = append(calls, value)
		}
		if node == nil {
			return
		}
		if _, found := indices[node]; found {
			return
		}
		if len(functions) >= invocationMaxFunctions {
			limited = true
			return
		}
		indices[node] = len(functions)
		if params != nil {
			simple = simple && params.Rest == nil
			for _, parameter := range params.List {
				_, identifier := parameter.Target.(*ast.Identifier)
				simple = simple && identifier && parameter.Initializer == nil
			}
		}
		functions = append(functions, invocationFunction{start: int(node.Idx0()), end: int(node.Idx1()), simple: simple})
	})
	work := 0
	spend := func() bool { work++; return work <= invocationMaxWork }
	type edge struct{ owner, target int }
	var edges []edge
	for _, call := range calls {
		if limited {
			break
		}
		if !literalInvocationArguments(call.ArgumentList) {
			continue
		}
		var target ast.Node
		switch callee := call.Callee.(type) {
		case *ast.FunctionLiteral:
			target = callee
		case *ast.ArrowFunctionLiteral:
			target = callee
		case *ast.Identifier:
			binding := e.lexicalBindingAt(callee.Name.String(), int(callee.Idx0()))
			if binding == nil || binding.invalid || binding.init == nil {
				continue
			}
			if !hoisted[binding.init] && binding.index >= int(call.Idx0()) {
				continue
			}
			target = binding.init
		}
		index, found := indices[target]
		if !found || !functions[index].simple {
			continue
		}
		// The closing parenthesis belongs to the invocation, outside an IIFE's
		// own function range, but still inside any enclosing caller or guard.
		position := int(call.Idx1()) - 1
		guarded := false
		for _, ranges := range [][]deadRange{e.deadRanges, e.conditionalRanges} {
			for _, region := range ranges {
				if !spend() {
					limited = true
					break
				}
				if region.start <= position && position < region.end {
					guarded = true
					break
				}
			}
			if guarded || limited {
				break
			}
		}
		if guarded || limited {
			continue
		}
		owner := -1
		for i, function := range functions {
			if !spend() {
				limited = true
				break
			}
			if function.start <= position && position < function.end && (owner < 0 || function.end-function.start < functions[owner].end-functions[owner].start) {
				owner = i
			}
		}
		edges = append(edges, edge{owner, index})
	}
	if !limited {
		for round := 0; round <= len(functions); round++ {
			changed := false
			for _, edge := range edges {
				if !spend() {
					limited = true
					break
				}
				if (edge.owner < 0 || functions[edge.owner].reached) && !functions[edge.target].reached {
					functions[edge.target].reached = true
					changed = true
				}
			}
			if !changed || limited {
				break
			}
		}
	}
	if limited {
		// Fail closed without dropping URLs or falling back to regex extraction.
		for _, scope := range e.lexicalScopes {
			if scope.function && scope.parent >= 0 {
				e.functionRanges = append(e.functionRanges, deadRange{scope.start, scope.end})
			}
		}
		return &AnalysisError{Kind: "function_invocation_limit", Recovered: true, Err: fmt.Errorf("function invocation analysis exceeds bounded work")}
	}
	for _, function := range functions {
		if !function.reached {
			e.functionRanges = append(e.functionRanges, deadRange{function.start, function.end})
		}
	}
	return nil
}

func (e *extractor) mergeFunctionRanges() {
	sort.Slice(e.functionRanges, func(i, j int) bool { return e.functionRanges[i].start < e.functionRanges[j].start })
	merged := e.functionRanges[:0]
	for _, region := range e.functionRanges {
		if len(merged) > 0 && region.start <= merged[len(merged)-1].end {
			if region.end > merged[len(merged)-1].end {
				merged[len(merged)-1].end = region.end
			}
		} else {
			merged = append(merged, region)
		}
	}
	e.functionRanges = merged
}

func (e *extractor) conditionalFunction(index int) bool {
	position := sort.Search(len(e.functionRanges), func(i int) bool { return e.functionRanges[i].end > index })
	return position < len(e.functionRanges) && e.functionRanges[position].start <= index
}

func literalInvocationArguments(arguments []ast.Expression) bool {
	for _, argument := range arguments {
		switch argument.(type) {
		case *ast.StringLiteral, *ast.NumberLiteral, *ast.BooleanLiteral, *ast.NullLiteral:
		default:
			return false
		}
	}
	return true
}
