package goja

import (
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/token"
	"github.com/winezer0/basecrawler/internal/jsext"
)

const navOrigin = "\x00origin\x00"
const navProtocol = "\x00protocol\x00"
const navHost = "\x00host\x00"

// computedNavigation extracts bounded return expressions from zero-argument
// functions passed to navigation sinks. Location projections remain conditional
// clues: no runtime origin, port, branch or interaction is assumed or executed.
func (e *extractor) computedNavigation(call *ast.CallExpression) []jsext.Request {
	obj, name := calleeOf(call.Callee)
	if !jsext.IsNavigationCall(obj, name) || len(call.ArgumentList) == 0 {
		return nil
	}
	if e.lexicalBindingAt(obj, int(call.Idx0())) != nil {
		return nil
	}
	invoke, ok := call.ArgumentList[0].(*ast.CallExpression)
	if !ok || len(invoke.ArgumentList) != 0 {
		return nil
	}
	fn := invoke.Callee
	if id, ok := fn.(*ast.Identifier); ok {
		binding := e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))
		if binding == nil || binding.invalid {
			return nil
		}
		fn = binding.init
	}
	var body *ast.BlockStatement
	var expression ast.Expression
	switch f := fn.(type) {
	case *ast.FunctionLiteral:
		if f.Async || f.Generator || f.ParameterList != nil && len(f.ParameterList.List) != 0 {
			return nil
		}
		body = f.Body
	case *ast.ArrowFunctionLiteral:
		if f.Async || f.ParameterList != nil && len(f.ParameterList.List) != 0 {
			return nil
		}
		switch b := f.Body.(type) {
		case *ast.BlockStatement:
			body = b
		case *ast.ExpressionBody:
			expression = b.Expression
		}
	default:
		return nil
	}
	aliases := map[string]string{}
	if body != nil {
		for _, statement := range body.List {
			var bindings []*ast.Binding
			switch st := statement.(type) {
			case *ast.VariableStatement:
				bindings = st.List
			case *ast.LexicalDeclaration:
				bindings = st.List
			case *ast.ReturnStatement:
				expression = st.Argument
			default:
				return nil
			}
			for _, binding := range bindings {
				path := expressionPath(binding.Initializer)
				if path != "window.location" && path != "document.location" && path != "location" {
					continue
				}
				if e.lexicalBindingAt(strings.Split(path, ".")[0], int(binding.Initializer.Idx0())) != nil {
					continue
				}
				pattern, ok := binding.Target.(*ast.ObjectPattern)
				if !ok {
					continue
				}
				for _, property := range pattern.Properties {
					key, alias := "", ""
					switch p := property.(type) {
					case *ast.PropertyKeyed:
						if p.Computed {
							continue
						}
						key = keyName(p.Key)
						if id, ok := p.Value.(*ast.Identifier); ok {
							alias = id.Name.String()
						}
					case *ast.PropertyShort:
						if p.Initializer == nil {
							key = p.Name.Name.String()
							alias = key
						}
					}
					if value := locationSymbol(key); value != "" && alias != "" {
						aliases[alias] = value
					}
				}
			}
		}
		walk(body, func(node any) {
			var target ast.Expression
			switch v := node.(type) {
			case *ast.AssignExpression:
				target = v.Left
			case *ast.UnaryExpression:
				if v.Operator.String() == "++" || v.Operator.String() == "--" {
					target = v.Operand
				}
			}
			if id := rootIdentifier(target); id != nil {
				delete(aliases, id.Name.String())
			}
		})
	}
	var out []jsext.Request
	seen := map[string]bool{}
	for _, raw := range e.navigationValues(expression, aliases, 0) {
		for _, prefix := range []string{navOrigin, navProtocol + "//" + navHost, "//" + navHost} {
			if strings.HasPrefix(raw, prefix) {
				raw = strings.TrimPrefix(raw, prefix)
				if raw == "" {
					raw = "/"
				}
				break
			}
		}
		raw = jsext.TrimCallURL(raw)
		if strings.ContainsRune(raw, 0) || !urlLike(raw) && !jsext.NavigationPath(raw) || seen[raw] {
			continue
		}
		seen[raw] = true
		out = append(out, jsext.Request{URL: raw, Method: "GET", Kind: "route", Evidence: jsext.EvidenceNavigation, Confidence: "clue", Conditional: true})
	}
	return out
}

func locationSymbol(name string) string {
	switch name {
	case "origin":
		return navOrigin
	case "protocol":
		return navProtocol
	case "host", "hostname":
		return navHost
	}
	return ""
}

func (e *extractor) navigationValues(expr ast.Expression, aliases map[string]string, depth int) []string {
	if expr == nil || depth > 16 {
		return nil
	}
	if value, certain := e.eval(expr); certain {
		return []string{value}
	}
	switch v := expr.(type) {
	case *ast.Identifier:
		if value := aliases[v.Name.String()]; value != "" {
			return []string{value}
		}
	case *ast.DotExpression:
		path := expressionPath(v.Left)
		if path == "window.location" || path == "document.location" || path == "location" {
			if e.lexicalBindingAt(strings.Split(path, ".")[0], int(v.Idx0())) != nil {
				return nil
			}
			if value := locationSymbol(v.Identifier.Name.String()); value != "" {
				return []string{value}
			}
		}
	case *ast.ConditionalExpression:
		if truth, known := e.staticTruth(v.Test, 0); known {
			if truth {
				return e.navigationValues(v.Consequent, aliases, depth+1)
			}
			return e.navigationValues(v.Alternate, aliases, depth+1)
		}
		a := e.navigationValues(v.Consequent, aliases, depth+1)
		b := e.navigationValues(v.Alternate, aliases, depth+1)
		if len(a)+len(b) <= 16 {
			return append(a, b...)
		}
	case *ast.BinaryExpression:
		if v.Operator == token.PLUS {
			return joinNavigationValues(e.navigationValues(v.Left, aliases, depth+1), e.navigationValues(v.Right, aliases, depth+1))
		}
	case *ast.TemplateLiteral:
		values := []string{""}
		for i, element := range v.Elements {
			if element != nil {
				values = joinNavigationValues(values, []string{element.Literal})
			}
			if i < len(v.Expressions) {
				values = joinNavigationValues(values, e.navigationValues(v.Expressions[i], aliases, depth+1))
			}
		}
		return values
	}
	return nil
}

func joinNavigationValues(left, right []string) []string {
	if len(left)*len(right) > 16 {
		return nil
	}
	var out []string
	for _, a := range left {
		for _, b := range right {
			if len(a)+len(b) <= 2048 {
				out = append(out, a+b)
			}
		}
	}
	return out
}
