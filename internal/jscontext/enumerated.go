package jscontext

import (
	"reflect"
	"sort"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/token"
)

// This pass discovers potential requests in functions guarded by an explicit
// finite object domain. It does not invoke framework callbacks or guess values.
type enumCell struct {
	v     value
	dirty bool
}
type enumScope struct {
	names  map[string]*enumCell
	parent *enumScope
}

func (s *enumScope) get(name string) *enumCell {
	for p := s; p != nil; p = p.parent {
		if c, ok := p.names[name]; ok {
			return c
		}
	}
	return nil
}

type enumFunction struct {
	params *ast.ParameterList
	body   *ast.BlockStatement
	scope  *enumScope
}
type enumScan struct {
	nodes     int
	depth     int
	exhausted bool
	functions []enumFunction
	scopes    map[ast.Node]*enumScope
}

func (e *evaluator) enumerated(program *ast.Program) {
	scan := enumScan{scopes: map[ast.Node]*enumScope{}}
	globals := &enumScope{names: map[string]*enumCell{"fetch": {v: value{kind: "builtin", s: "fetch"}}, "$fetch": {v: value{kind: "builtin", s: "fetch"}}}}
	scan.block(program.Body, globals, nil, program)
	if scan.exhausted {
		return
	}
	// Analyze after the complete mutation pass: even a later alias write must
	// invalidate an earlier candidate. No partially scanned domains are trusted.
	for _, f := range scan.functions {
		if len(e.out) >= 256 {
			return
		}
		if f.params == nil || f.params.Rest != nil {
			continue
		}
		parameters := map[string]bool{}
		for _, b := range f.params.List {
			if id, ok := b.Target.(*ast.Identifier); ok {
				parameters[id.Name.String()] = true
			}
		}
		for i, stmt := range f.body.List {
			branch, ok := stmt.(*ast.IfStatement)
			if !ok {
				continue
			}
			test := branch.Test
			negative := false
			if n, ok := test.(*ast.UnaryExpression); ok && n.Operator == token.NOT {
				negative = true
				test = n.Operand
			}
			in, ok := test.(*ast.BinaryExpression)
			if !ok || in.Operator != token.IN {
				continue
			}
			param, ok := in.Left.(*ast.Identifier)
			if !ok || !parameters[param.Name.String()] {
				continue
			}
			table, ok := in.Right.(*ast.Identifier)
			if !ok {
				continue
			}
			domain := f.scope.get(table.Name.String())
			input := f.scope.get(param.Name.String())
			if domain == nil || domain.dirty || domain.v.kind != "object" || len(domain.v.obj) == 0 || len(domain.v.obj) > 16 || input == nil || input.dirty {
				continue
			}
			var statements []ast.Statement
			scope := f.scope
			if negative {
				if branch.Alternate != nil || !bareReturn(branch.Consequent) {
					continue
				}
				statements = f.body.List[i+1:]
			} else {
				body, ok := branch.Consequent.(*ast.BlockStatement)
				if !ok {
					continue
				}
				statements = body.List
				scope = scan.scopes[body]
				if scope == nil {
					continue
				}
			}
			if scope.get(param.Name.String()) != input {
				continue
			}
			keys := make([]string, 0, len(domain.v.obj))
			for key := range domain.v.obj {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				env := enumEnvironment(scope)
				env.set(param.Name.String(), text(key))
				for _, statement := range statements {
					switch n := statement.(type) {
					case *ast.ReturnStatement:
						e.enumCall(n.Argument, env)
					case *ast.ExpressionStatement:
						e.enumCall(n.Expression, env)
					case *ast.VariableStatement:
						for _, b := range n.List {
							e.enumCall(b.Initializer, env)
						}
					case *ast.LexicalDeclaration:
						for _, b := range n.List {
							e.enumCall(b.Initializer, env)
						}
					}
					// Do not discover requests after an unconditional exit.
					if _, ok := statement.(*ast.ReturnStatement); ok {
						break
					}
				}
			}
		}
	}
}

func bareReturn(stmt ast.Statement) bool {
	if r, ok := stmt.(*ast.ReturnStatement); ok {
		return r.Argument == nil
	}
	if b, ok := stmt.(*ast.BlockStatement); ok && len(b.List) == 1 {
		return bareReturn(b.List[0])
	}
	return false
}

func enumEnvironment(s *enumScope) *scope {
	env := &scope{vars: map[string]value{}}
	for p := s; p != nil; p = p.parent {
		for name, c := range p.names {
			if _, exists := env.vars[name]; !exists {
				env.vars[name] = value{}
				if !c.dirty {
					env.vars[name] = c.v
				}
			}
		}
	}
	return env
}

// Only the direct request expression of a straight-line statement is eligible.
// Nested unknown branches/callbacks and arbitrary methods are never evaluated.
func (e *evaluator) enumCall(expr ast.Expression, s *scope) {
	if a, ok := expr.(*ast.AwaitExpression); ok {
		expr = a.Argument
	}
	call, ok := expr.(*ast.CallExpression)
	if !ok {
		return
	}
	id, ok := call.Callee.(*ast.Identifier)
	if !ok {
		return
	}
	callee := s.get(id.Name.String())
	if callee.kind != "builtin" || callee.s != "fetch" || len(call.ArgumentList) == 0 {
		return
	}
	if !enumPure(call.ArgumentList[0], 0) {
		return
	}
	target := e.eval(call.ArgumentList[0], s)
	method := text("GET")
	if len(call.ArgumentList) > 1 {
		options, ok := call.ArgumentList[1].(*ast.ObjectLiteral)
		if !ok {
			return
		}
		for _, property := range options.Value {
			p, ok := property.(*ast.PropertyKeyed)
			if !ok || p.Computed {
				return
			}
			name := ""
			switch key := p.Key.(type) {
			case *ast.Identifier:
				name = key.Name.String()
			case *ast.StringLiteral:
				name = key.Value.String()
			}
			if name == "method" {
				if !enumPure(p.Value, 0) {
					return
				}
				method = e.eval(p.Value, s)
			}
		}
	}
	before := len(e.out)
	e.emit(method, target)
	if len(e.out) > before {
		e.out[len(e.out)-1].Source = "js-context:enum-request"
	}
}

func enumPure(expr ast.Expression, depth int) bool {
	if expr == nil || depth > 16 {
		return false
	}
	switch n := expr.(type) {
	case *ast.StringLiteral, *ast.NumberLiteral, *ast.BooleanLiteral, *ast.NullLiteral, *ast.Identifier:
		return true
	case *ast.BinaryExpression:
		return n.Operator == token.PLUS && enumPure(n.Left, depth+1) && enumPure(n.Right, depth+1)
	case *ast.TemplateLiteral:
		if n.Tag != nil {
			return false
		}
		for _, x := range n.Expressions {
			if !enumPure(x, depth+1) {
				return false
			}
		}
		return true
	case *ast.ObjectLiteral:
		for _, p := range n.Value {
			q, ok := p.(*ast.PropertyKeyed)
			if !ok || q.Computed || q.Kind != ast.PropertyKindValue {
				return false
			}
			if id, ok := q.Key.(*ast.Identifier); ok && id.Name.String() == "__proto__" {
				return false
			}
			if key, ok := q.Key.(*ast.StringLiteral); ok && key.Value.String() == "__proto__" {
				return false
			}
		}
		return true
	}
	return false
}

func (s *enumScan) spend() bool {
	s.nodes++
	if s.nodes > 1000000 {
		s.exhausted = true
		return false
	}
	return true
}
func (s *enumScan) block(list []ast.Statement, parent *enumScope, params *ast.ParameterList, node ast.Node) {
	if !s.spend() || s.depth >= 64 {
		s.exhausted = true
		return
	}
	s.depth++
	defer func() { s.depth-- }()
	env := &enumScope{names: map[string]*enumCell{}, parent: parent}
	s.scopes[node] = env
	if _, program := node.(*ast.Program); program || params != nil {
		s.hoistVars(reflect.ValueOf(list), env)
	}
	if params != nil {
		for _, b := range params.List {
			if id, ok := b.Target.(*ast.Identifier); ok {
				env.names[id.Name.String()] = &enumCell{}
			}
		}
	}
	// Register names first, including unknown bindings, to preserve shadowing.
	type init struct {
		name     string
		expr     ast.Expression
		constant bool
	}
	var initializers []init
	for _, stmt := range list {
		var bindings []*ast.Binding
		constant := false
		switch n := stmt.(type) {
		case *ast.VariableStatement:
			bindings = n.List
		case *ast.LexicalDeclaration:
			bindings = n.List
			constant = n.Token == token.CONST
		case *ast.FunctionDeclaration:
			if n.Function.Name != nil {
				env.names[n.Function.Name.Name.String()] = &enumCell{}
			}
		}
		for _, b := range bindings {
			if id, ok := b.Target.(*ast.Identifier); ok {
				env.names[id.Name.String()] = &enumCell{}
				initializers = append(initializers, init{id.Name.String(), b.Initializer, constant})
			} else {
				s.bindingNames(b.Target, env)
			}
		}
	}
	for _, b := range initializers {
		if alias, ok := b.expr.(*ast.Identifier); ok {
			if c := env.get(alias.Name.String()); c != nil && c.v.kind == "object" {
				env.names[b.name] = c
				continue
			}
		}
		if b.constant && enumPure(b.expr, 0) {
			ev := evaluator{seen: map[string]bool{}}
			// Only keys matter for object domains; do not execute object values.
			if obj, ok := b.expr.(*ast.ObjectLiteral); ok {
				keys := map[string]value{}
				for _, property := range obj.Value {
					p := property.(*ast.PropertyKeyed)
					switch k := p.Key.(type) {
					case *ast.Identifier:
						keys[k.Name.String()] = value{}
					case *ast.StringLiteral:
						keys[k.Value.String()] = value{}
					default:
						keys = nil
					}
					if keys == nil {
						break
					}
				}
				if keys != nil {
					env.names[b.name].v = value{kind: "object", obj: keys}
				}
			} else {
				env.names[b.name].v = ev.eval(b.expr, enumEnvironment(env))
			}
		}
	}
	if params != nil {
		if body, ok := node.(*ast.BlockStatement); ok {
			s.functions = append(s.functions, enumFunction{params, body, env})
		}
	}
	for _, stmt := range list {
		s.walk(reflect.ValueOf(stmt), env, 0)
	}
}

func (s *enumScan) bindingNames(node any, env *enumScope) {
	// Destructured names are unknown, but must still shadow outer constants.
	var visit func(reflect.Value)
	visit = func(v reflect.Value) {
		if !v.IsValid() || !s.spend() {
			return
		}
		if v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return
			}
			if v.CanInterface() {
				if id, ok := v.Interface().(*ast.Identifier); ok {
					env.names[id.Name.String()] = &enumCell{}
					return
				}
			}
			visit(v.Elem())
			return
		}
		switch v.Kind() {
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				visit(v.Field(i))
			}
		case reflect.Slice:
			for i := 0; i < v.Len(); i++ {
				visit(v.Index(i))
			}
		}
	}
	visit(reflect.ValueOf(node))
}

func (s *enumScan) walk(v reflect.Value, env *enumScope, depth int) {
	if !v.IsValid() || depth > 128 || !s.spend() {
		if depth > 128 {
			s.exhausted = true
		}
		return
	}
	if v.Kind() == reflect.Interface {
		if !v.IsNil() {
			s.walk(v.Elem(), env, depth+1)
		}
		return
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return
		}
		if v.CanInterface() {
			switch n := v.Interface().(type) {
			case *ast.FunctionLiteral:
				parent := env
				if n.Name != nil {
					parent = &enumScope{names: map[string]*enumCell{n.Name.Name.String(): {}}, parent: env}
				}
				s.block(n.Body.List, parent, n.ParameterList, n.Body)
				return
			case *ast.ArrowFunctionLiteral:
				if body, ok := n.Body.(*ast.BlockStatement); ok {
					s.block(body.List, env, n.ParameterList, body)
				}
				return
			case *ast.BlockStatement:
				s.block(n.List, env, nil, n)
				return
			case *ast.AssignExpression:
				enumDirty(n.Left, env)
				s.escape(n.Right, env)
			case *ast.UnaryExpression:
				if n.Operator == token.INCREMENT || n.Operator == token.DECREMENT || n.Operator == token.DELETE {
					enumDirty(n.Operand, env)
				}
			case *ast.CallExpression:
				for _, arg := range n.ArgumentList {
					s.escape(arg, env)
				}
				if dot, ok := n.Callee.(*ast.DotExpression); ok {
					if _, direct := dot.Left.(*ast.Identifier); direct {
						s.escape(dot.Left, env)
					}
					switch dot.Identifier.Name.String() {
					case "push", "pop", "shift", "unshift", "splice", "sort", "reverse", "fill", "copyWithin":
						enumDirty(dot.Left, env)
					}
				}
			}
		}
		s.walk(v.Elem(), env, depth+1)
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).Name != "DeclarationList" {
				s.walk(v.Field(i), env, depth+1)
			}
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			s.walk(v.Index(i), env, depth+1)
		}
	}
}

func (s *enumScan) escape(expr ast.Expression, env *enumScope) {
	if !s.spend() {
		return
	}
	switch n := expr.(type) {
	case *ast.Identifier:
		if c := env.get(n.Name.String()); c != nil && c.v.kind == "object" {
			c.dirty = true
		}
	case *ast.ArrayLiteral:
		for _, v := range n.Value {
			s.escape(v, env)
		}
	case *ast.ObjectLiteral:
		for _, p := range n.Value {
			switch q := p.(type) {
			case *ast.PropertyKeyed:
				s.escape(q.Value, env)
			case *ast.PropertyShort:
				if c := env.get(q.Name.Name.String()); c != nil && c.v.kind == "object" {
					c.dirty = true
				}
			}
		}
	}
}

func (s *enumScan) hoistVars(v reflect.Value, env *enumScope) {
	if !v.IsValid() || !s.spend() {
		return
	}
	if v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return
		}
		if v.CanInterface() {
			switch n := v.Interface().(type) {
			case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
				return
			case *ast.VariableStatement:
				for _, b := range n.List {
					s.bindingNames(b.Target, env)
				}
				return
			}
		}
		s.hoistVars(v.Elem(), env)
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).Name != "DeclarationList" {
				s.hoistVars(v.Field(i), env)
			}
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			s.hoistVars(v.Index(i), env)
		}
	}
}

func enumDirty(expr ast.Expression, env *enumScope) {
	switch n := expr.(type) {
	case *ast.Identifier:
		if c := env.get(n.Name.String()); c != nil {
			c.dirty = true
		}
	case *ast.DotExpression:
		enumDirty(n.Left, env)
	case *ast.BracketExpression:
		enumDirty(n.Left, env)
	}
}
