package goja

import (
	"sort"

	"github.com/dop251/goja/ast"
)

type lexicalScope struct {
	start, end, parent int
	function           bool
	bindings           map[string]*lexicalBinding
}
type lexicalBinding struct {
	init    ast.Expression
	index   int
	invalid bool
}

// Build declaration scopes before evaluation: an unknown local declaration must
// shadow outer constants, even when the declaration occurs after a reference.
func (e *extractor) collectLexicalBindings(root ast.Node) {
	e.lexicalScopes = []lexicalScope{{start: int(root.Idx0()), end: int(root.Idx1()), parent: -1, function: true}}
	walk(root, func(n any) {
		var node ast.Node
		function := false
		switch v := n.(type) {
		case *ast.FunctionLiteral:
			node = v
			function = true
		case *ast.ArrowFunctionLiteral:
			node = v
			function = true
		case *ast.BlockStatement:
			node = v
		case *ast.ForStatement:
			node = v
		case *ast.ForInStatement:
			node = v
		case *ast.ForOfStatement:
			node = v
		case *ast.CatchStatement:
			node = v
		}
		if node != nil {
			e.lexicalScopes = append(e.lexicalScopes, lexicalScope{start: int(node.Idx0()), end: int(node.Idx1()), function: function})
		}
	})
	sort.SliceStable(e.lexicalScopes, func(i, j int) bool {
		a, b := e.lexicalScopes[i], e.lexicalScopes[j]
		if a.start != b.start {
			return a.start < b.start
		}
		return a.end > b.end
	})
	var stack []int
	for i := range e.lexicalScopes {
		scope := &e.lexicalScopes[i]
		for len(stack) > 0 && e.lexicalScopes[stack[len(stack)-1]].end <= scope.start {
			stack = stack[:len(stack)-1]
		}
		scope.parent = -1
		if len(stack) > 0 {
			scope.parent = stack[len(stack)-1]
		}
		scope.bindings = map[string]*lexicalBinding{}
		stack = append(stack, i)
	}
	// Parameters are unknown input bindings, not outer constants.
	for _, params := range e.parameterScopes {
		for i := range e.lexicalScopes {
			scope := &e.lexicalScopes[i]
			if scope.function && scope.start == params.start && scope.end == params.end {
				for name := range params.names {
					scope.bindings[name] = &lexicalBinding{invalid: true, index: params.start}
				}
				break
			}
		}
	}

	var unknown func(ast.Node, int)
	unknown = func(target ast.Node, scope int) {
		if target == nil || scope < 0 {
			return
		}
		// Visit binding positions only; default initializer references are not declarations.
		switch v := target.(type) {
		case *ast.Identifier:
			e.lexicalScopes[scope].bindings[v.Name.String()] = &lexicalBinding{invalid: true, index: int(v.Idx0())}
		case *ast.PropertyShort:
			unknown(&v.Name, scope)
		case *ast.PropertyKeyed:
			unknown(v.Value, scope)
		case *ast.AssignExpression:
			unknown(v.Left, scope)
		case *ast.Binding:
			unknown(v.Target, scope)
		case *ast.ObjectPattern:
			for _, p := range v.Properties {
				unknown(p, scope)
			}
			unknown(v.Rest, scope)
		case *ast.ArrayPattern:
			for _, p := range v.Elements {
				unknown(p, scope)
			}
			unknown(v.Rest, scope)
		}
	}
	declare := func(list []*ast.Binding, hoisted bool) {
		for _, b := range list {
			scope := e.lexicalScopeAt(int(b.Idx0()))
			if hoisted {
				for scope >= 0 && !e.lexicalScopes[scope].function {
					scope = e.lexicalScopes[scope].parent
				}
			}
			if scope < 0 {
				continue
			}
			if id, ok := b.Target.(*ast.Identifier); ok {
				name := id.Name.String()
				binding := &lexicalBinding{init: b.Initializer, index: int(b.Idx0())}
				if e.lexicalScopes[scope].bindings[name] != nil {
					binding.invalid = true
				}
				e.lexicalScopes[scope].bindings[name] = binding
			} else {
				unknown(b.Target, scope)
			}
		}
	}
	walk(root, func(n any) {
		switch v := n.(type) {
		case *ast.VariableStatement:
			declare(v.List, true)
		case *ast.LexicalDeclaration:
			declare(v.List, false)
		case *ast.ForLoopInitializerVarDeclList:
			declare(v.List, true)
		case *ast.ForLoopInitializerLexicalDecl:
			declare(v.LexicalDeclaration.List, false)
		case *ast.ForDeclaration:
			unknown(v.Target, e.lexicalScopeAt(int(v.Idx0())))
		case *ast.ForIntoVar:
			declare([]*ast.Binding{v.Binding}, true)
			if b := e.lexicalBindingAt(bindingName(v.Binding), int(v.Idx0())); b != nil {
				b.invalid = true
			}
		case *ast.CatchStatement:
			unknown(v.Parameter, e.lexicalScopeAt(int(v.Idx0())))
		case *ast.FunctionDeclaration:
			fn := v.Function
			if fn.Name != nil {
				scope := e.lexicalScopeAt(int(fn.Idx0()))
				if scope >= 0 {
					scope = e.lexicalScopes[scope].parent
				}
				if scope >= 0 {
					name := fn.Name.Name.String()
					invalid := e.lexicalScopes[scope].bindings[name] != nil
					e.lexicalScopes[scope].bindings[name] = &lexicalBinding{init: fn, index: int(fn.Idx0()), invalid: invalid}
				}
			}

		}
	})
	// Any write makes a binding unsuitable for constant propagation. This also
	// covers writes in closures; execution, not source order, decides their timing.
	walk(root, func(n any) {
		var target ast.Expression
		switch v := n.(type) {
		case *ast.AssignExpression:
			target = v.Left
		case *ast.UnaryExpression:
			if v.Operator.String() == "++" || v.Operator.String() == "--" {
				target = v.Operand
			}
		}
		if id := rootIdentifier(target); id != nil {
			if b := e.lexicalBindingAt(id.Name.String(), int(id.Idx0())); b != nil {
				b.invalid = true
			}
		}
	})
}

func rootIdentifier(target ast.Expression) *ast.Identifier {
	for depth := 0; target != nil && depth < 32; depth++ {
		switch value := target.(type) {
		case *ast.Identifier:
			return value
		case *ast.DotExpression:
			target = value.Left
		case *ast.BracketExpression:
			target = value.Left
		default:
			return nil
		}
	}
	return nil
}

func (e *extractor) lexicalScopeAt(index int) int {
	i := sort.Search(len(e.lexicalScopes), func(i int) bool { return e.lexicalScopes[i].start > index }) - 1
	for i >= 0 {
		s := e.lexicalScopes[i]
		if index >= s.start && index < s.end {
			return i
		}
		i = s.parent
	}
	return -1
}
func (e *extractor) lexicalBindingAt(name string, index int) *lexicalBinding {
	for scope, depth := e.lexicalScopeAt(index), 0; scope >= 0 && depth < 128; scope, depth = e.lexicalScopes[scope].parent, depth+1 {
		if binding := e.lexicalScopes[scope].bindings[name]; binding != nil {
			return binding
		}
	}
	return nil
}
func (e *extractor) lexicalString(name string, index int) (string, bool) {
	binding := e.lexicalBindingAt(name, index)
	if binding == nil || binding.invalid || binding.init == nil || binding.index > index {
		return "EXPR", false
	}
	if e.evaluating == nil {
		e.evaluating = map[*lexicalBinding]bool{}
	}
	if e.evaluating[binding] || len(e.evaluating) > 64 {
		return "EXPR", false
	}
	e.evaluating[binding] = true
	defer delete(e.evaluating, binding)
	return e.eval(binding.init)
}

// bindingName is only used to invalidate simple loop iteration assignments.
func bindingName(b *ast.Binding) string {
	if id, ok := b.Target.(*ast.Identifier); ok {
		return id.Name.String()
	}
	return ""
}
