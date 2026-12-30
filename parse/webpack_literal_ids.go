package parse

import (
	"reflect"
	"sort"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"github.com/dop251/goja/token"
)

// Mapless filenames have no finite ID set. Only literal calls belonging to the
// same lexical runtime can supply that set; evidence never crosses scripts.
type webpackLiteralTemplate struct {
	start      int
	expression chunkExpr
}

type webpackBinding struct {
	declarations  int
	invalid       bool
	paths         []string
	templates     []chunkExpr
	loaders       int
	handlerTables int
	ids           map[string]bool
}

type webpackScope struct {
	parent   *webpackScope
	function bool
	names    map[string]*webpackBinding
}

func (s *webpackScope) declare(target ast.BindingTarget) bool {
	switch target := target.(type) {
	case *ast.Identifier:
		name := target.Name.String()
		if s.names[name] == nil {
			s.names[name] = &webpackBinding{ids: map[string]bool{}}
		}
		s.names[name].declarations++
		return true
	case *ast.ArrayPattern:
		for _, element := range target.Elements {
			if element != nil && !s.declareExpression(element) {
				return false
			}
		}
		return target.Rest == nil || s.declareExpression(target.Rest)
	case *ast.ObjectPattern:
		for _, property := range target.Properties {
			switch p := property.(type) {
			case *ast.PropertyShort:
				if !s.declare(&p.Name) {
					return false
				}
			case *ast.PropertyKeyed:
				if !s.declareExpression(p.Value) {
					return false
				}
			default:
				return false
			}
		}
		return target.Rest == nil || s.declareExpression(target.Rest)
	}
	return false
}

func (s *webpackScope) declareExpression(expression ast.Expression) bool {
	if target, ok := expression.(ast.BindingTarget); ok {
		return s.declare(target)
	}
	if binding, ok := expression.(*ast.Binding); ok {
		return s.declare(binding.Target)
	}
	return false
}

func (s *webpackScope) resolve(id *ast.Identifier) *webpackBinding {
	for ; s != nil; s = s.parent {
		if b := s.names[id.Name.String()]; b != nil {
			return b
		}
	}
	return nil
}

type webpackScopedNode struct {
	node  ast.Node
	scope *webpackScope
}

func webpackNodes(program *ast.Program) ([]webpackScopedNode, bool, bool) {
	root := &webpackScope{function: true, names: map[string]*webpackBinding{}}
	var nodes []webpackScopedNode
	seen := map[ast.Node]bool{}
	declarations := map[*ast.FunctionLiteral]bool{}
	valid := true
	limited := false
	var walk func(reflect.Value, *webpackScope)
	walk = func(v reflect.Value, scope *webpackScope) {
		if !valid || !v.IsValid() {
			return
		}
		if v.Kind() == reflect.Interface {
			if !v.IsNil() {
				walk(v.Elem(), scope)
			}
			return
		}
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return
			}
			if n, ok := v.Interface().(ast.Node); ok {
				if seen[n] {
					return
				}
				seen[n] = true
				if len(nodes) >= 100000 {
					valid = false
					limited = true
					return
				}
				switch n := n.(type) {
				case *ast.WithStatement, *ast.ClassLiteral:
					valid = false
					return
				case *ast.FunctionDeclaration:
					declarations[n.Function] = true
					if n.Function.Name != nil {
						valid = scope.declare(n.Function.Name)
					}
				case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
					scope = &webpackScope{parent: scope, function: true, names: map[string]*webpackBinding{}}
					var params *ast.ParameterList
					if fn, ok := n.(*ast.FunctionLiteral); ok {
						params = fn.ParameterList
						if fn.Name != nil && !declarations[fn] {
							valid = scope.declare(fn.Name)
						}
					} else {
						params = n.(*ast.ArrowFunctionLiteral).ParameterList
					}
					if params != nil {
						for _, b := range params.List {
							valid = valid && scope.declare(b.Target)
						}
						if params.Rest != nil {
							id, ok := params.Rest.(*ast.Identifier)
							valid = valid && ok && scope.declare(id)
						}
					}
				case *ast.BlockStatement, *ast.CatchStatement, *ast.ForInStatement, *ast.ForOfStatement, *ast.ForStatement:
					scope = &webpackScope{parent: scope, names: map[string]*webpackBinding{}}
					if c, ok := n.(*ast.CatchStatement); ok && c.Parameter != nil {
						valid = scope.declare(c.Parameter)
					}
				case *ast.VariableStatement:
					function := scope
					for !function.function {
						function = function.parent
					}
					for _, b := range n.List {
						valid = valid && function.declare(b.Target)
					}
				case *ast.LexicalDeclaration:
					for _, b := range n.List {
						valid = valid && scope.declare(b.Target)
					}
				case *ast.ForDeclaration:
					valid = scope.declare(n.Target)
				case *ast.ForIntoVar:
					function := scope
					for !function.function {
						function = function.parent
					}
					valid = function.declare(n.Binding.Target)
				case *ast.ForLoopInitializerVarDeclList:
					function := scope
					for !function.function {
						function = function.parent
					}
					for _, b := range n.List {
						valid = valid && function.declare(b.Target)
					}
				}
				nodes = append(nodes, webpackScopedNode{n, scope})
			}
			walk(v.Elem(), scope)
			return
		}
		switch v.Kind() {
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				if v.Field(i).CanInterface() && v.Type().Field(i).Name != "DeclarationList" && v.Type().Field(i).Name != "File" {
					walk(v.Field(i), scope)
				}
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i), scope)
			}
		}
	}
	walk(reflect.ValueOf(program), root)
	return nodes, valid, limited
}

func webpackMember(expression ast.Expression) (*ast.Identifier, string) {
	switch x := expression.(type) {
	case *ast.DotExpression:
		id, _ := x.Left.(*ast.Identifier)
		return id, x.Identifier.Name.String()
	case *ast.BracketExpression:
		id, _ := x.Left.(*ast.Identifier)
		if key, ok := x.Member.(*ast.StringLiteral); ok {
			return id, key.Value.String()
		}
		return id, ""
	}
	return nil, ""
}

func webpackLiteralID(expression ast.Expression) (string, bool) {
	var value string
	switch x := expression.(type) {
	case *ast.StringLiteral:
		value = x.Value.String()
	case *ast.NumberLiteral:
		var ok bool
		value, ok = filenameNumberKey(x.Literal)
		if !ok {
			return "", false
		}
	default:
		return "", false
	}
	if value == "" || len(value) > 200 || value == "." || value == ".." {
		return "", false
	}
	for _, c := range value {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("_-.@$", c)) {
			return "", false
		}
	}
	return value, true
}

func (tl *tokenList) webpackLiteralChunks(templates []webpackLiteralTemplate) []Chunk {
	// Avoid a second AST for runtime-only or caller-only responses, including
	// separately emitted Next.js runtime and entry files.
	hasLiteral := false
	for i := 1; i+2 < len(tl.toks); i++ {
		if tl.identIs(i, "e") && tl.is(i-1, ".") && tl.is(i+1, "(") && (tl.kind(i+2) == TokString || tl.kind(i+2) == TokNumber) {
			hasLiteral = true
			break
		}
	}
	if !hasLiteral {
		return nil
	}
	if len(tl.src) > 2<<20 {
		tl.truncated = true
		return nil
	}
	program, err := parser.ParseFile(nil, "", tl.src, 0)
	if err != nil || tl.truncated {
		return nil
	}
	nodes, valid, limited := webpackNodes(program)
	tl.truncated = tl.truncated || limited
	if !valid {
		return nil
	}
	bindings, valid := tl.webpackBindings(nodes, templates)
	if !valid {
		return nil
	}
	proofs := webpackLoaders(nodes)
	var out []Chunk
	for b := range bindings {
		proof := proofs[b]
		if !webpackUsableRuntime(b, proof) {
			continue
		}
		expr := b.templates[0]
		expr.keys = b.ids
		for _, chunk := range expr.render(b.paths[0]) {
			if strings.HasSuffix(chunk.Path, ".js") || strings.HasSuffix(chunk.Path, ".mjs") {
				chunk.Source = "webpack.literal-id"
				out = append(out, chunk)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	if len(out) > 256 {
		tl.truncated = true
		out = out[:256]
	}
	return out
}

func webpackUsableRuntime(b *webpackBinding, proof *webpackLoaderProof) bool {
	return !b.invalid && b.declarations == 1 && b.loaders == 1 && len(b.paths) == 1 && len(b.templates) == 1 && proof != nil && !proof.invalid && (proof.direct || b.handlerTables == 1 && proof.delegates && proof.indirect)
}

func (tl *tokenList) webpackBindings(nodes []webpackScopedNode, templates []webpackLiteralTemplate) (map[*webpackBinding]bool, bool) {
	byStart := map[int]chunkExpr{}
	for _, t := range templates {
		byStart[t.start] = t.expression
	}
	bindings := map[*webpackBinding]bool{}
	for _, item := range nodes {
		s := item.scope
		switch n := item.node.(type) {
		case *ast.AssignExpression:
			if _, pattern := n.Left.(ast.Pattern); pattern {
				return nil, false
			}
			if bracket, ok := n.Left.(*ast.BracketExpression); ok {
				if owner, key := webpackMember(bracket.Left); owner != nil && key == "f" {
					if b := s.resolve(owner); b != nil {
						b.invalid = true
					}
				}
			}
			if id, ok := n.Left.(*ast.Identifier); ok {
				if b := s.resolve(id); b != nil {
					b.invalid = true
				}
			}
			id, member := webpackMember(n.Left)
			if id != nil {
				if b := s.resolve(id); b != nil {
					bindings[b] = true
					if member == "" {
						b.invalid = true
					} else if member == "u" {
						expr, ok := byStart[int(n.Idx0())-1]
						if !ok || n.Operator != token.ASSIGN {
							b.invalid = true
						} else {
							b.templates = append(b.templates, expr)
						}
					} else if member == "p" {
						value, ok := n.Right.(*ast.StringLiteral)
						if !ok || n.Operator != token.ASSIGN {
							b.invalid = true
						} else {
							b.paths = append(b.paths, value.Value.String())
						}
					} else if member == "e" {
						switch n.Right.(type) {
						case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
							b.loaders++
						default:
							b.invalid = true
						}
					} else if member == "f" {
						b.handlerTables++
						if object, ok := n.Right.(*ast.ObjectLiteral); !ok || len(object.Value) != 0 || b.handlerTables > 1 || n.Operator != token.ASSIGN {
							b.invalid = true
						}
					}
				}
			}
			if id, ok := n.Right.(*ast.Identifier); ok {
				if b := s.resolve(id); b != nil {
					b.invalid = true // Alias writes cannot be tracked locally.
				}
			}
			if id, key := webpackMember(n.Right); id != nil && key == "f" {
				if b := s.resolve(id); b != nil {
					b.invalid = true
				}
			}
		case *ast.Binding:
			// A named function expression has a second binding for the same
			// function object. Do not merge it with an outer variable's runtime.
			if fn, ok := n.Initializer.(*ast.FunctionLiteral); ok && fn.Name != nil {
				if id, ok := n.Target.(*ast.Identifier); ok {
					if b := s.resolve(id); b != nil {
						b.invalid = true
					}
				}
			}
			if id, key := webpackMember(n.Initializer); id != nil && key == "f" {
				if b := s.resolve(id); b != nil {
					b.invalid = true
				}
			}
			switch n.Target.(type) {
			case *ast.ArrayPattern, *ast.ObjectPattern:
				if n.Initializer != nil {
					if _, simple := n.Initializer.(*ast.Identifier); !simple {
						// Webpack's deferred queue destructures queue[index]. Any
						// owner of such an access becomes ineligible as a runtime;
						// unrelated queue locals need not invalidate the script.
						access, indexed := n.Initializer.(*ast.BracketExpression)
						if !indexed {
							return nil, false
						}
						owner, named := access.Left.(*ast.Identifier)
						if !named {
							return nil, false
						}
						if b := s.resolve(owner); b != nil {
							b.invalid = true
						}
					}
				}
			}
			if id, ok := n.Initializer.(*ast.Identifier); ok {
				if b := s.resolve(id); b != nil {
					b.invalid = true
				}
			}
		case *ast.UnaryExpression:
			if n.Operator == token.INCREMENT || n.Operator == token.DECREMENT || n.Operator == token.DELETE {
				if id, ok := n.Operand.(*ast.Identifier); ok {
					if b := s.resolve(id); b != nil {
						b.invalid = true
					}
				}
				if id, _ := webpackMember(n.Operand); id != nil {
					if b := s.resolve(id); b != nil {
						b.invalid = true
					}
				}
			}
		case *ast.ForIntoExpression:
			if id, ok := n.Expression.(*ast.Identifier); ok {
				if b := s.resolve(id); b != nil {
					b.invalid = true
				}
			}
		case *ast.CallExpression:
			if id, ok := n.Callee.(*ast.Identifier); ok && id.Name.String() == "eval" {
				return nil, false
			}
			id, member := webpackMember(n.Callee)
			if id != nil {
				if b := s.resolve(id); b != nil && member == "e" && len(n.ArgumentList) == 1 {
					if value, ok := webpackLiteralID(n.ArgumentList[0]); ok {
						if !b.ids[value] && len(b.ids) >= 256 {
							tl.truncated = true
						} else {
							b.ids[value] = true
						}
					}
				}
			}
			if id != nil && (id.Name.String() == "Object" || id.Name.String() == "Reflect") && (member == "assign" || member == "defineProperty" || member == "defineProperties" || member == "setPrototypeOf" || member == "set" || member == "deleteProperty") && len(n.ArgumentList) > 0 {
				if target, ok := n.ArgumentList[0].(*ast.Identifier); ok {
					if b := s.resolve(target); b != nil {
						b.invalid = true
					}
				}
				if target, key := webpackMember(n.ArgumentList[0]); target != nil && key == "f" {
					if b := s.resolve(target); b != nil {
						b.invalid = true
					}
				}
			}
		}
	}
	return bindings, true
}
