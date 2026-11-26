// Package jscontext performs bounded, pure AST evaluation of request arguments.
// It never executes site JavaScript, callbacks, arbitrary methods, or network IO.
package jscontext

import (
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"github.com/dop251/goja/token"
	"github.com/evanw/esbuild/pkg/api"
	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsext"
)

type value struct {
	kind  string
	s     string
	n     int
	b     bool
	obj   map[string]value
	arr   []value
	query url.Values
	fn    *function
}
type function struct {
	params *ast.ParameterList
	body   ast.ConciseBody
	scope  *scope
}
type scope struct {
	vars   map[string]value
	parent *scope
}

func (s *scope) get(k string) value {
	for p := s; p != nil; p = p.parent {
		if v, ok := p.vars[k]; ok {
			return v
		}
	}
	return value{}
}
func (s *scope) set(k string, v value) {
	for p := s; p != nil; p = p.parent {
		if _, ok := p.vars[k]; ok {
			p.vars[k] = v
			return
		}
	}
	s.vars[k] = v
}
func text(s string) value {
	if len(s) > 8192 {
		return value{}
	}
	return value{kind: "string", s: s}
}
func number(n int) value { return value{kind: "number", n: n} }
func truth(v value) (bool, bool) {
	switch v.kind {
	case "bool":
		return v.b, true
	case "string":
		return v.s != "", true
	case "number":
		return v.n != 0, true
	case "null":
		return false, true
	}
	return false, false
}

type evaluator struct {
	steps, depth int
	base         *url.URL
	out          []base.Request
	seen         map[string]bool
}

// Extract only evaluates scripts with an observed document context. A script URL
// is not treated as window.location, and unknown expressions never become URLs.
func Extract(src []byte, document, resolutionBase *url.URL) []base.Request {
	if document == nil || len(src) > 2<<20 || (!strings.Contains(string(src), "fetch") && !strings.Contains(string(src), "XMLHttpRequest")) {
		return nil
	}
	program, err := parser.ParseFile(nil, "", src, 0)
	if err != nil {
		converted := api.Transform(string(src), api.TransformOptions{Loader: api.LoaderJS, Format: api.FormatCommonJS, Target: api.ES2017, Supported: map[string]bool{"dynamic-import": false}})
		if len(converted.Errors) > 0 || len(converted.Code) > 4<<20 {
			return nil
		}
		program, err = parser.ParseFile(nil, "", converted.Code, 0)
		if err != nil {
			return nil
		}
	}
	loc := value{kind: "object", obj: map[string]value{"href": text(document.String()), "origin": text(document.Scheme + "://" + document.Host), "host": text(document.Host), "hostname": text(document.Hostname()), "port": text(document.Port()), "pathname": text(document.EscapedPath()), "search": text(""), "hash": text("")}}
	if document.RawQuery != "" {
		loc.obj["search"] = text("?" + document.RawQuery)
	}
	if document.Fragment != "" {
		loc.obj["hash"] = text("#" + document.Fragment)
	}
	globals := &scope{vars: map[string]value{"location": loc, "fetch": {kind: "builtin", s: "fetch"}, "XMLHttpRequest": {kind: "builtin", s: "xhr"}, "URL": {kind: "builtin", s: "URL"}, "URLSearchParams": {kind: "builtin", s: "url-search-params"}, "JSON": {kind: "object", obj: map[string]value{"stringify": {kind: "builtin", s: "json-stringify"}}}}}
	globals.vars["window"] = value{kind: "object", obj: map[string]value{"location": loc, "fetch": globals.vars["fetch"], "XMLHttpRequest": globals.vars["XMLHttpRequest"], "URL": globals.vars["URL"], "URLSearchParams": globals.vars["URLSearchParams"]}}
	local := &scope{vars: map[string]value{}, parent: globals}
	e := evaluator{base: resolutionBase, seen: map[string]bool{}}
	if e.base == nil {
		e.base = document
	}
	e.hoist(program.Body, local)
	for _, s := range program.Body {
		_, _, ok := e.statement(s, local)
		if !ok {
			e.invalidate(s, local)
		}
	}
	// Use a separate budget after straight-line evaluation: large framework
	// initialization must not starve finite-domain request discovery.
	enum := evaluator{base: e.base, seen: e.seen, out: e.out}
	enum.enumerated(program)
	callbacks := evaluator{base: e.base, seen: e.seen, out: enum.out}
	callbacks.eventCallbacks(program, local)
	return callbacks.out
}

func (e *evaluator) spend() bool { e.steps++; return e.steps <= 20000 && e.depth < 16 }
func (e *evaluator) hoist(list []ast.Statement, s *scope) {
	for _, stmt := range list {
		switch n := stmt.(type) {
		case *ast.FunctionDeclaration:
			if n.Function.Name != nil {
				s.vars[n.Function.Name.Name.String()] = value{kind: "function", fn: &function{n.Function.ParameterList, n.Function.Body, s}}
			}
		case *ast.VariableStatement:
			for _, b := range n.List {
				if id, ok := b.Target.(*ast.Identifier); ok {
					if _, exists := s.vars[id.Name.String()]; !exists {
						s.vars[id.Name.String()] = value{}
					}
				}
			}
		case *ast.LexicalDeclaration:
			for _, b := range n.List {
				if id, ok := b.Target.(*ast.Identifier); ok {
					if _, exists := s.vars[id.Name.String()]; !exists {
						s.vars[id.Name.String()] = value{}
					}
				}
			}
		case *ast.BlockStatement:
			e.hoistVars(n, s)
		case *ast.IfStatement:
			e.hoistVars(n, s)
		}
	}
}
func (e *evaluator) hoistVars(stmt ast.Statement, s *scope) {
	switch n := stmt.(type) {
	case *ast.VariableStatement:
		for _, b := range n.List {
			if id, ok := b.Target.(*ast.Identifier); ok {
				if _, exists := s.vars[id.Name.String()]; !exists {
					s.vars[id.Name.String()] = value{}
				}
			}
		}
	case *ast.BlockStatement:
		for _, child := range n.List {
			e.hoistVars(child, s)
		}
	case *ast.IfStatement:
		e.hoistVars(n.Consequent, s)
		e.hoistVars(n.Alternate, s)
	}
}
func (e *evaluator) statement(stmt ast.Statement, s *scope) (value, bool, bool) {
	if stmt == nil {
		return value{}, false, true
	}
	if !e.spend() {
		return value{}, false, false
	}
	switch n := stmt.(type) {
	case *ast.EmptyStatement, *ast.FunctionDeclaration:
		return value{}, false, true
	case *ast.ExpressionStatement:
		e.eval(n.Expression, s)
		return value{}, false, true
	case *ast.ReturnStatement:
		return e.eval(n.Argument, s), true, true
	case *ast.VariableStatement:
		e.bind(n.List, s, true)
		return value{}, false, true
	case *ast.LexicalDeclaration:
		e.bind(n.List, s, false)
		return value{}, false, true
	case *ast.BlockStatement:
		inner := &scope{vars: map[string]value{}, parent: s}
		for _, child := range n.List {
			switch c := child.(type) {
			case *ast.LexicalDeclaration:
				for _, b := range c.List {
					if id, ok := b.Target.(*ast.Identifier); ok {
						inner.vars[id.Name.String()] = value{}
					}
				}
			case *ast.FunctionDeclaration:
				if c.Function.Name != nil {
					inner.vars[c.Function.Name.Name.String()] = value{kind: "function", fn: &function{c.Function.ParameterList, c.Function.Body, inner}}
				}
			}
		}
		for _, child := range n.List {
			v, ret, ok := e.statement(child, inner)
			if ret || !ok {
				return v, ret, ok
			}
		}
		return value{}, false, true
	case *ast.IfStatement:
		b, ok := truth(e.eval(n.Test, s))
		if !ok {
			return value{}, false, false
		}
		if b {
			return e.statement(n.Consequent, s)
		}
		return e.statement(n.Alternate, s)
	}
	return value{}, false, false
}
func (e *evaluator) bind(bindings []*ast.Binding, s *scope, assign bool) {
	for _, b := range bindings {
		if id, ok := b.Target.(*ast.Identifier); ok && b.Initializer != nil {
			v := e.eval(b.Initializer, s)
			if assign {
				s.set(id.Name.String(), v)
			} else {
				s.vars[id.Name.String()] = v
			}
		}
	}
}

func (e *evaluator) eval(expr ast.Expression, s *scope) value {
	if expr == nil || !e.spend() {
		return value{}
	}
	e.depth++
	defer func() { e.depth-- }()
	switch n := expr.(type) {
	case *ast.StringLiteral:
		return text(n.Value.String())
	case *ast.NumberLiteral:
		i, err := strconv.Atoi(n.Literal)
		if err == nil {
			return number(i)
		}
	case *ast.BooleanLiteral:
		return value{kind: "bool", b: n.Value}
	case *ast.NullLiteral:
		return value{kind: "null"}
	case *ast.Identifier:
		return s.get(n.Name.String())
	case *ast.DotExpression:
		return member(e.eval(n.Left, s), n.Identifier.Name.String())
	case *ast.BracketExpression:
		k := e.eval(n.Member, s)
		if k.kind == "number" {
			k = text(strconv.Itoa(k.n))
		}
		if k.kind == "string" {
			return member(e.eval(n.Left, s), k.s)
		}
	case *ast.FunctionLiteral:
		return value{kind: "function", fn: &function{n.ParameterList, n.Body, s}}
	case *ast.ArrowFunctionLiteral:
		return value{kind: "function", fn: &function{n.ParameterList, n.Body, s}}
	case *ast.SequenceExpression:
		var v value
		for _, x := range n.Sequence {
			v = e.eval(x, s)
		}
		return v
	case *ast.AwaitExpression:
		return e.eval(n.Argument, s)
	case *ast.ObjectLiteral:
		v := value{kind: "object", obj: map[string]value{}}
		for _, p := range n.Value {
			switch p := p.(type) {
			case *ast.PropertyKeyed:
				if p.Kind != ast.PropertyKindValue {
					return value{}
				}
				key := ""
				if id, ok := p.Key.(*ast.Identifier); ok && !p.Computed {
					key = id.Name.String()
				} else {
					q := e.eval(p.Key, s)
					if q.kind != "string" {
						return value{}
					}
					key = q.s
				}
				v.obj[key] = e.eval(p.Value, s)
			case *ast.PropertyShort:
				v.obj[p.Name.Name.String()] = s.get(p.Name.Name.String())
			default:
				return value{}
			}
		}
		return v
	case *ast.ArrayLiteral:
		v := value{kind: "array"}
		for _, x := range n.Value {
			v.arr = append(v.arr, e.eval(x, s))
		}
		return v
	case *ast.TemplateLiteral:
		if n.Tag != nil {
			return value{}
		}
		var b strings.Builder
		for i, part := range n.Elements {
			if !part.Valid {
				return value{}
			}
			b.WriteString(part.Parsed.String())
			if i < len(n.Expressions) {
				v := e.eval(n.Expressions[i], s)
				if v.kind == "number" {
					v = text(strconv.Itoa(v.n))
				}
				if v.kind != "string" {
					return value{}
				}
				b.WriteString(v.s)
			}
		}
		return text(b.String())
	case *ast.UnaryExpression:
		v := e.eval(n.Operand, s)
		switch n.Operator {
		case token.NOT:
			b, ok := truth(v)
			if ok {
				return value{kind: "bool", b: !b}
			}
		case token.MINUS:
			if v.kind == "number" {
				return number(-v.n)
			}
		}
	case *ast.ConditionalExpression:
		b, ok := truth(e.eval(n.Test, s))
		if ok {
			if b {
				return e.eval(n.Consequent, s)
			}
			return e.eval(n.Alternate, s)
		}
	case *ast.BinaryExpression:
		a := e.eval(n.Left, s)
		if n.Operator == token.LOGICAL_AND || n.Operator == token.LOGICAL_OR {
			b, ok := truth(a)
			if !ok {
				return value{}
			}
			if n.Operator == token.LOGICAL_AND && !b || n.Operator == token.LOGICAL_OR && b {
				return a
			}
			return e.eval(n.Right, s)
		}
		b := e.eval(n.Right, s)
		switch n.Operator {
		case token.PLUS:
			if a.kind == "number" && b.kind == "number" {
				return number(a.n + b.n)
			}
			if a.kind == "number" {
				a = text(strconv.Itoa(a.n))
			}
			if b.kind == "number" {
				b = text(strconv.Itoa(b.n))
			}
			if a.kind == "string" && b.kind == "string" {
				return text(a.s + b.s)
			}
		case token.STRICT_EQUAL, token.EQUAL, token.STRICT_NOT_EQUAL, token.NOT_EQUAL:
			if a.kind != "" && a.kind == b.kind && (a.kind == "string" || a.kind == "number" || a.kind == "bool") {
				eq := a.s == b.s && a.n == b.n && a.b == b.b
				if n.Operator == token.STRICT_NOT_EQUAL || n.Operator == token.NOT_EQUAL {
					eq = !eq
				}
				return value{kind: "bool", b: eq}
			}
		}
	case *ast.AssignExpression:
		v := e.eval(n.Right, s)
		if n.Operator != token.ASSIGN {
			v = value{}
		}
		if id, ok := n.Left.(*ast.Identifier); ok {
			s.set(id.Name.String(), v)
		} else if m, ok := n.Left.(*ast.DotExpression); ok {
			o := e.eval(m.Left, s)
			if o.kind == "object" {
				o.obj[m.Identifier.Name.String()] = v
			}
		} else if m, ok := n.Left.(*ast.BracketExpression); ok {
			o := e.eval(m.Left, s)
			key := e.eval(m.Member, s)
			if o.kind == "object" {
				if key.kind == "string" {
					o.obj[key.s] = v
				} else {
					taintObject(o)
				}
			}
		}
		return v
	case *ast.NewExpression:
		callee := e.eval(n.Callee, s)
		if callee.kind == "builtin" && callee.s == "xhr" {
			return value{kind: "xhr"}
		}
		if callee.kind == "builtin" && callee.s == "url-search-params" {
			query := url.Values{}
			if len(n.ArgumentList) > 0 {
				input := e.eval(n.ArgumentList[0], s)
				if input.kind != "string" {
					return value{}
				}
				query, _ = url.ParseQuery(strings.TrimPrefix(input.s, "?"))
			}
			return value{kind: "search-params", query: query}
		}
		if callee.kind == "builtin" && callee.s == "URL" {
			args := e.args(n.ArgumentList, s)
			if len(args) > 0 && args[0].kind == "string" {
				b := e.base
				if len(args) > 1 {
					if args[1].kind != "string" {
						return value{}
					}
					b, _ = url.Parse(args[1].s)
				}
				u, err := url.Parse(args[0].s)
				if err == nil && b != nil {
					u = b.ResolveReference(u)
					return value{kind: "object", obj: map[string]value{"href": text(u.String()), "pathname": text(u.EscapedPath()), "origin": text(u.Scheme + "://" + u.Host)}}
				}
			}
		}
	case *ast.CallExpression:
		return e.call(n, s)
	}
	return value{}
}
func member(v value, k string) value {
	if v.kind == "object" {
		return v.obj[k]
	}
	if k == "length" {
		if v.kind == "string" {
			return number(len(utf16.Encode([]rune(v.s))))
		}
		if v.kind == "array" {
			return number(len(v.arr))
		}
	}
	if v.kind == "array" {
		i, err := strconv.Atoi(k)
		if err == nil && i >= 0 && i < len(v.arr) {
			return v.arr[i]
		}
	}
	return value{}
}
func (e *evaluator) args(exprs []ast.Expression, s *scope) []value {
	var out []value
	for _, x := range exprs {
		out = append(out, e.eval(x, s))
	}
	return out
}
func (e *evaluator) call(n *ast.CallExpression, s *scope) value {
	if dot, ok := n.Callee.(*ast.DotExpression); ok {
		receiver := e.eval(dot.Left, s)
		name := dot.Identifier.Name.String()
		args := e.args(n.ArgumentList, s)
		if receiver.kind == "xhr" && name == "open" && len(args) >= 2 {
			e.emit(args[0], args[1])
			return value{}
		}
		if receiver.kind == "search-params" && len(args) == 1 && args[0].kind == "string" {
			switch name {
			case "get":
				values := receiver.query[args[0].s]
				if len(values) == 0 {
					return value{kind: "null"}
				}
				return text(values[0])
			case "getAll":
				values := receiver.query[args[0].s]
				out := value{kind: "array"}
				for _, item := range values {
					out.arr = append(out.arr, text(item))
				}
				return out
			case "has":
				return value{kind: "bool", b: len(receiver.query[args[0].s]) > 0}
			case "delete":
				receiver.query.Del(args[0].s)
				return value{}
			}
		}
		if receiver.kind == "string" {
			return stringCall(receiver.s, name, args)
		}
		if receiver.kind == "array" && name == "join" && len(args) == 1 && args[0].kind == "string" {
			var parts []string
			for _, v := range receiver.arr {
				if v.kind != "string" {
					return value{}
				}
				parts = append(parts, v.s)
			}
			return text(strings.Join(parts, args[0].s))
		}
		callee := member(receiver, name)
		if callee.kind == "builtin" && callee.s == "json-stringify" && len(args) == 1 && args[0].kind == "object" {
			return value{kind: "json-body", obj: args[0].obj}
		}
		if callee.kind != "function" {
			taintObject(receiver)
			e.unknownArgs(args)
		}
		return e.invoke(callee, args)
	}
	callee := e.eval(n.Callee, s)
	args := e.args(n.ArgumentList, s)
	if callee.kind == "builtin" && callee.s == "json-stringify" && len(args) == 1 && args[0].kind == "object" {
		return value{kind: "json-body", obj: args[0].obj}
	}
	if callee.kind == "builtin" && callee.s == "fetch" && len(args) > 0 {
		method := text("GET")
		var options value
		if len(args) > 1 {
			if args[1].kind != "object" {
				return value{}
			}
			options = args[1]
			if m, exists := args[1].obj["method"]; exists {
				method = m
			}
		}
		e.emit(method, args[0], options)
		return value{}
	}
	if callee.kind != "function" {
		e.unknownArgs(args)
	}
	return e.invoke(callee, args)
}
func taintObject(v value) {
	for k := range v.obj {
		v.obj[k] = value{}
	}
}
func (e *evaluator) unknownArgs(args []value) {
	for _, v := range args {
		taintObject(v)
		if v.fn != nil {
			e.invalidate(v.fn.body, v.fn.scope)
		}
	}
}

// Unsupported branches/loops invalidate writes rather than reusing stale
// constants after them. Function bodies are considered only if invoked.
func (e *evaluator) invalidate(node any, s *scope) {
	var visit func(reflect.Value)
	visit = func(v reflect.Value) {
		if !v.IsValid() || !e.spend() {
			return
		}
		if v.Kind() == reflect.Interface {
			if !v.IsNil() {
				visit(v.Elem())
			}
			return
		}
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return
			}
			if v.CanInterface() {
				switch n := v.Interface().(type) {
				case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
					return
				case *ast.AssignExpression:
					switch left := n.Left.(type) {
					case *ast.Identifier:
						s.set(left.Name.String(), value{})
					case *ast.DotExpression:
						taintObject(e.eval(left.Left, s))
					case *ast.BracketExpression:
						taintObject(e.eval(left.Left, s))
					}
				case *ast.Binding:
					if id, ok := n.Target.(*ast.Identifier); ok {
						s.set(id.Name.String(), value{})
					}
				case *ast.UnaryExpression:
					if n.Operator == token.INCREMENT || n.Operator == token.DECREMENT {
						if id, ok := n.Operand.(*ast.Identifier); ok {
							s.set(id.Name.String(), value{})
						}
					}
				}
			}
			visit(v.Elem())
			return
		}
		switch v.Kind() {
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				if v.Type().Field(i).Name != "DeclarationList" {
					visit(v.Field(i))
				}
			}
		case reflect.Slice:
			for i := 0; i < v.Len(); i++ {
				visit(v.Index(i))
			}
		}
	}
	visit(reflect.ValueOf(node))
}
func (e *evaluator) invoke(v value, args []value) value {
	if v.kind != "function" || e.depth >= 14 {
		return value{}
	}
	f := v.fn
	s := &scope{vars: map[string]value{}, parent: f.scope}
	if f.params != nil {
		if f.params.Rest != nil {
			return value{}
		}
		for i, b := range f.params.List {
			id, ok := b.Target.(*ast.Identifier)
			if !ok {
				return value{}
			}
			v := value{}
			if i < len(args) {
				v = args[i]
			}
			s.vars[id.Name.String()] = v
		}
	}
	switch body := f.body.(type) {
	case *ast.ExpressionBody:
		return e.eval(body.Expression, s)
	case *ast.BlockStatement:
		e.hoist(body.List, s)
		for _, stmt := range body.List {
			v, ret, ok := e.statement(stmt, s)
			if !ok {
				e.invalidate(stmt, s)
				return value{}
			}
			if ret {
				return v
			}
		}
	}
	return value{}
}
func (e *evaluator) emit(method, target value, options ...value) {
	if method.kind != "string" || target.kind != "string" {
		return
	}
	m := strings.ToUpper(method.s)
	switch m {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
	default:
		return
	}
	u, err := url.Parse(target.s)
	if err != nil {
		return
	}
	u = e.base.ResolveReference(u)
	if u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || strings.ContainsAny(u.String(), "{}\r\n") {
		return
	}
	key := m + " " + u.String()
	if e.seen[key] || len(e.out) >= 256 {
		return
	}
	e.seen[key] = true
	request := base.Request{Raw: u.String(), Method: m, Source: "js-context:request"}
	if len(options) > 0 {
		if body := options[0].obj["body"]; body.kind == "json-body" {
			for key := range body.obj {
				request.JSONBodyParams = append(request.JSONBodyParams, key)
			}
			sort.Strings(request.JSONBodyParams)
			request.Params = append(request.Params, request.JSONBodyParams...)
		}
		if headers := options[0].obj["headers"]; headers.kind == "object" {
			for name, value := range headers.obj {
				if value.kind == "string" {
					request.Headers = jsext.SetStaticHeader(request.Headers, name, value.s)
				}
			}
		}
	}
	e.out = append(e.out, request)
}

func stringCall(str, name string, args []value) value {
	if len(args) == 0 {
		switch name {
		case "toLowerCase":
			return text(strings.ToLower(str))
		case "toUpperCase":
			return text(strings.ToUpper(str))
		case "trim":
			return text(strings.TrimSpace(str))
		}
	}
	if len(args) == 1 && args[0].kind == "string" {
		switch name {
		case "indexOf", "lastIndexOf":
			i := strings.Index(str, args[0].s)
			if name == "lastIndexOf" {
				i = strings.LastIndex(str, args[0].s)
			}
			if i < 0 {
				return number(-1)
			}
			return number(len(utf16.Encode([]rune(str[:i]))))
		case "split":
			if args[0].s == "" {
				return value{}
			}
			v := value{kind: "array"}
			for _, p := range strings.Split(str, args[0].s) {
				if len(v.arr) >= 128 {
					return value{}
				}
				v.arr = append(v.arr, text(p))
			}
			return v
		}
	}
	if name == "replace" && len(args) == 2 && args[0].kind == "string" && args[1].kind == "string" && !strings.Contains(args[1].s, "$") {
		return text(strings.Replace(str, args[0].s, args[1].s, 1))
	}
	if name != "slice" && name != "substr" && name != "substring" {
		return value{}
	}
	if len(args) < 1 || len(args) > 2 || args[0].kind != "number" {
		return value{}
	}
	runes := utf16.Encode([]rune(str))
	size := len(runes)
	start := args[0].n
	end := size
	clamp := func(n int) int {
		if n < 0 {
			return 0
		}
		if n > size {
			return size
		}
		return n
	}
	if name != "substring" && start < 0 {
		start += size
	}
	start = clamp(start)
	if len(args) == 2 {
		if args[1].kind != "number" {
			return value{}
		}
		end = args[1].n
		if name == "substr" {
			if end < 0 {
				end = 0
			}
			end = start + end
		} else if name == "slice" && end < 0 {
			end += size
		}
		end = clamp(end)
	}
	if name == "substring" && start > end {
		start, end = end, start
	}
	if start > end {
		end = start
	}
	return text(string(utf16.Decode(runes[start:end])))
}
