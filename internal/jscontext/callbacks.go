package jscontext

import (
	"reflect"
	"sort"
	"strings"

	"github.com/dop251/goja/ast"
)

// eventCallbacks evaluates only handlers attached through standard DOM event
// APIs or static on* properties. It never executes the surrounding component.
func (e *evaluator) eventCallbacks(program *ast.Program, globals *scope) {
	seen := map[*function]bool{}
	visited := map[ast.Node]bool{}
	e.scanHandlerBlock(program.Body, globals, seen, visited, 0, false)
}

func (e *evaluator) scanHandlerBlock(list []ast.Statement, parent *scope, seen map[*function]bool, visited map[ast.Node]bool, depth int, bindLocals bool) {
	if depth > 32 || len(e.out) >= 256 {
		return
	}
	s := parent
	if bindLocals {
		s = &scope{vars: map[string]value{}, parent: parent}
		e.hoist(list, s)
	}
	mutated := assignedNames(list)
	for _, stmt := range list {
		if !e.spend() {
			return
		}
		switch n := stmt.(type) {
		case *ast.VariableStatement:
			for _, binding := range n.List {
				if id, ok := binding.Target.(*ast.Identifier); bindLocals && ok && !mutated[id.Name.String()] && contextPure(binding.Initializer, 0) {
					s.vars[id.Name.String()] = e.eval(binding.Initializer, s)
				}
			}
		case *ast.LexicalDeclaration:
			for _, binding := range n.List {
				if id, ok := binding.Target.(*ast.Identifier); bindLocals && ok && !mutated[id.Name.String()] && contextPure(binding.Initializer, 0) {
					s.vars[id.Name.String()] = e.eval(binding.Initializer, s)
				}
			}
		}
		e.scanHandlers(stmt, s, seen)
		e.scanReturnedRequestHandlers(stmt, s, seen)
		e.scanNestedFunctions(stmt, s, seen, visited, depth+1)
	}
}

func (e *evaluator) scanNestedFunctions(node any, s *scope, seen map[*function]bool, visited map[ast.Node]bool, depth int) {
	walkASTNoFunctions(reflect.ValueOf(node), func(node any) {
		if depth > 32 {
			return
		}
		switch n := node.(type) {
		case *ast.MethodDefinition:
			if n.Body == nil || visited[n.Body] || !containsRequestSink(n.Body.Body) {
				return
			}
			visited[n.Body] = true
			fn := e.eval(n.Body, s)
			if fn.kind == "function" && fn.fn != nil {
				copy := *fn.fn
				copy.scope = cloneScope(fn.fn.scope)
				e.invoke(value{kind: "function", fn: &copy}, nil)
			}
		case *ast.FunctionDeclaration:
			if n.Function.Name == nil || visited[n] {
				return
			}
			visited[n] = true
			fn := s.get(n.Function.Name.Name.String())
			e.scanFunction(fn.fn, seen, visited, depth+1)
		case *ast.FunctionLiteral:
			if visited[n] {
				return
			}
			visited[n] = true
			fn := e.eval(n, s)
			e.scanFunction(fn.fn, seen, visited, depth+1)
		case *ast.ArrowFunctionLiteral:
			if visited[n] {
				return
			}
			visited[n] = true
			fn := e.eval(n, s)
			e.scanFunction(fn.fn, seen, visited, depth+1)
		}
	})
}

func containsRequestSink(node any) bool {
	found := false
	walkASTNoFunctions(reflect.ValueOf(node), func(value any) {
		call, ok := value.(*ast.CallExpression)
		if !ok {
			return
		}
		switch callee := call.Callee.(type) {
		case *ast.Identifier:
			if callee.Name.String() == "fetch" || callee.Name.String() == "$fetch" {
				found = true
			}
		case *ast.DotExpression:
			if callee.Identifier.Name.String() == "fetch" || callee.Identifier.Name.String() == "open" {
				found = true
			}
		}
	})
	return found
}

func (e *evaluator) scanFunction(fn *function, seen map[*function]bool, visited map[ast.Node]bool, depth int) {
	if fn == nil || depth > 32 || len(e.out) >= 256 {
		return
	}
	body, ok := fn.body.(*ast.BlockStatement)
	if !ok {
		if expression, ok := fn.body.(*ast.ExpressionBody); ok {
			e.scanHandlers(expression.Expression, fn.scope, seen)
			e.scanNestedFunctions(expression.Expression, fn.scope, seen, visited, depth+1)
		}
		return
	}
	if visited[body] {
		return
	}
	visited[body] = true
	e.scanHandlerBlock(body.List, fn.scope, seen, visited, depth+1, true)
}

func assignedNames(node any) map[string]bool {
	mutated := map[string]bool{}
	walkAST(reflect.ValueOf(node), func(value any) {
		var target ast.Expression
		switch n := value.(type) {
		case *ast.AssignExpression:
			target = n.Left
		case *ast.UnaryExpression:
			if n.Operator.String() == "++" || n.Operator.String() == "--" || n.Operator.String() == "delete" {
				target = n.Operand
			}
		}
		for depth := 0; target != nil && depth < 32; depth++ {
			switch n := target.(type) {
			case *ast.Identifier:
				mutated[n.Name.String()] = true
				target = nil
			case *ast.DotExpression:
				target = n.Left
			case *ast.BracketExpression:
				target = n.Left
			default:
				target = nil
			}
		}
	})
	return mutated
}

func (e *evaluator) scanHandlers(node any, s *scope, seen map[*function]bool) {
	walkASTNoFunctions(reflect.ValueOf(node), func(node any) {
		var callback ast.Expression
		switch n := node.(type) {
		case *ast.CallExpression:
			dot, ok := n.Callee.(*ast.DotExpression)
			name := ""
			if ok {
				name = dot.Identifier.Name.String()
			} else if id, ok := n.Callee.(*ast.Identifier); ok {
				name = id.Name.String()
			}
			if !eventRegistrar(name) || len(n.ArgumentList) < 2 {
				return
			}
			for i, argument := range n.ArgumentList {
				event, ok := argument.(*ast.StringLiteral)
				if !ok || !knownEvent(event.Value.String()) {
					continue
				}
				for _, handler := range n.ArgumentList[i+1:] {
					candidate := e.eval(handler, s)
					if candidate.kind == "function" && candidate.fn != nil && containsRequestSink(candidate.fn.body) {
						invokeRequestHandler(e, candidate, seen)
					}
				}
				return
			}
			return
		case *ast.PropertyKeyed:
			if !knownHandlerProperty(keyString(n.Key)) {
				return
			}
			callback = n.Value
		default:
			return
		}
		v := e.eval(callback, s)
		if v.kind == "function" && v.fn != nil && containsRequestSink(v.fn.body) {
			invokeRequestHandler(e, v, seen)
		}
	})
}

func (e *evaluator) scanReturnedRequestHandlers(node any, s *scope, seen map[*function]bool) {
	walkASTNoFunctions(reflect.ValueOf(node), func(node any) {
		ret, ok := node.(*ast.ReturnStatement)
		if !ok || ret.Argument == nil {
			return
		}
		returned := e.eval(ret.Argument, s)
		if returned.kind != "object" {
			return
		}
		keys := make([]string, 0, len(returned.obj))
		for key := range returned.obj {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			handler := returned.obj[key]
			if handler.kind == "function" && handler.fn != nil && containsRequestSink(handler.fn.body) {
				invokeRequestHandler(e, handler, seen)
			}
		}
	})
}

func invokeRequestHandler(e *evaluator, handler value, seen map[*function]bool) {
	if handler.fn == nil || seen[handler.fn] {
		return
	}
	seen[handler.fn] = true
	copy := *handler.fn
	copy.scope = cloneScope(handler.fn.scope)
	e.invoke(value{kind: "function", fn: &copy}, nil)
}

func eventRegistrar(name string) bool {
	lower := strings.ToLower(name)
	return lower == "addeventlistener" || lower == "listen" || lower == "on" || lower == "listener" || strings.HasSuffix(lower, "listener")
}

func cloneScope(source *scope) *scope {
	if source == nil {
		return nil
	}
	parent := cloneScope(source.parent)
	out := &scope{vars: make(map[string]value, len(source.vars)), parent: parent}
	for key, value := range source.vars {
		out.vars[key] = value
	}
	return out
}

func keyString(expression ast.Expression) string {
	switch key := expression.(type) {
	case *ast.Identifier:
		return key.Name.String()
	case *ast.StringLiteral:
		return key.Value.String()
	default:
		return ""
	}
}

func knownHandlerProperty(name string) bool {
	name = strings.ToLower(name)
	if !strings.HasPrefix(name, "on") {
		return false
	}
	return knownEvent(strings.TrimPrefix(name, "on"))
}

func knownEvent(name string) bool {
	switch strings.ToLower(name) {
	case "click", "dblclick", "submit", "reset", "change", "input", "beforeinput",
		"focus", "blur", "focusin", "focusout", "keydown", "keyup", "keypress",
		"mousedown", "mouseup", "mousemove", "mouseenter", "mouseleave", "mouseover", "mouseout",
		"pointerdown", "pointerup", "pointermove", "touchstart", "touchend", "touchmove",
		"load", "error", "scroll", "resize", "contextmenu", "drag", "dragstart", "dragend", "drop",
		"animationstart", "animationend", "transitionend":
		return true
	default:
		return false
	}
}

func contextPure(expression ast.Expression, depth int) bool {
	if expression == nil || depth > 32 {
		return false
	}
	child := func(items ...ast.Expression) bool {
		for _, item := range items {
			if !contextPure(item, depth+1) {
				return false
			}
		}
		return true
	}
	switch n := expression.(type) {
	case *ast.StringLiteral, *ast.NumberLiteral, *ast.BooleanLiteral, *ast.NullLiteral, *ast.Identifier, *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
		return true
	case *ast.MetaProperty:
		return true
	case *ast.DotExpression:
		return contextPure(n.Left, depth+1)
	case *ast.BracketExpression:
		return child(n.Left, n.Member)
	case *ast.BinaryExpression:
		return child(n.Left, n.Right)
	case *ast.ConditionalExpression:
		return child(n.Test, n.Consequent, n.Alternate)
	case *ast.TemplateLiteral:
		if n.Tag != nil {
			return false
		}
		return child(n.Expressions...)
	case *ast.NewExpression:
		id, ok := n.Callee.(*ast.Identifier)
		if !ok || id.Name.String() != "URLSearchParams" {
			return false
		}
		return child(n.ArgumentList...)
	case *ast.CallExpression:
		dot, ok := n.Callee.(*ast.DotExpression)
		if !ok || len(n.ArgumentList) > 1 {
			return false
		}
		name := dot.Identifier.Name.String()
		if name != "get" && name != "getAll" && name != "has" && name != "toString" {
			return false
		}
		return child(dot.Left) && child(n.ArgumentList...)
	case *ast.ObjectLiteral:
		for _, property := range n.Value {
			switch keyed := property.(type) {
			case *ast.PropertyKeyed:
				if keyed.Kind != ast.PropertyKindValue || !contextPure(keyed.Value, depth+1) {
					return false
				}
			case *ast.PropertyShort:
			default:
				return false
			}
		}
		return true
	default:
		return false
	}
}

func walkAST(value reflect.Value, visit func(any)) {
	if !value.IsValid() {
		return
	}
	if value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return
		}
		if value.CanInterface() {
			if node, ok := value.Interface().(ast.Node); ok {
				visit(node)
			}
		}
		walkAST(value.Elem(), visit)
		return
	}
	switch value.Kind() {
	case reflect.Struct:
		for i := 0; i < value.NumField(); i++ {
			walkAST(value.Field(i), visit)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < value.Len(); i++ {
			walkAST(value.Index(i), visit)
		}
	}
}

func walkASTNoFunctions(value reflect.Value, visit func(any)) {
	if !value.IsValid() {
		return
	}
	if value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return
		}
		if value.CanInterface() {
			if node, ok := value.Interface().(ast.Node); ok {
				visit(node)
				switch node.(type) {
				case *ast.FunctionDeclaration, *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
					return
				}
			}
		}
		walkASTNoFunctions(value.Elem(), visit)
		return
	}
	switch value.Kind() {
	case reflect.Struct:
		for i := 0; i < value.NumField(); i++ {
			walkASTNoFunctions(value.Field(i), visit)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < value.Len(); i++ {
			walkASTNoFunctions(value.Index(i), visit)
		}
	}
}
