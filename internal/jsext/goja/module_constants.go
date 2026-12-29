package goja

import (
	"sort"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/token"
	"github.com/winezer0/basecrawler/internal/jsext"
)

// ModuleDependencies lists statically bound import specifiers without loading them.
func ModuleDependencies(src []byte) []string {
	return SummarizeModule(src, nil).Dependencies
}

func moduleDependencies(e *extractor) []string {
	seen := map[string]bool{}
	for _, binding := range e.modules {
		seen[binding.path] = true
	}
	var out []string
	for key := range seen {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// ExtractWithImports resolves only downloaded, proven primitive ESM exports.
// Keys are the original import specifiers; source is never executed.
func ExtractWithImports(src []byte, imports map[string]map[string]string) ([]jsext.Request, error) {
	rows, _, err := extractWithImports(src, imports)
	return rows, err
}

func (e *extractor) importedConstant(dot *ast.DotExpression) (string, bool) {
	id, ok := dot.Left.(*ast.Identifier)
	if !ok {
		return "EXPR", false
	}
	module, ok := e.modules[id.Name.String()]
	binding := e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))
	if !ok || binding == nil || binding != module.binding || binding.invalid {
		return "EXPR", false
	}
	value, ok := e.importValues[module.path][dot.Identifier.Name.String()]
	if !ok || len(value) > 4096 {
		return "EXPR", false
	}
	return value, true
}

// ModuleConstants summarizes explicit named immutable string exports. Mutable
// bindings, getters, calls and star re-exports remain unknown. Generated export
// accessors are inspected as syntax; they are never invoked.
func ModuleConstants(src []byte, imports map[string]map[string]string) map[string]string {
	return SummarizeModule(src, imports).Exports
}

// ModuleSummary shares one syntax analysis between dependency and export discovery.
// It retains strings only, never a parsed program or executable module state.
type ModuleSummary struct {
	Dependencies []string
	Exports      map[string]string
}

// SummarizeModule computes the two static module summaries in one parser pass.
func SummarizeModule(src []byte, imports map[string]map[string]string) ModuleSummary {
	out := map[string]string{}
	summary := ModuleSummary{Exports: out}
	f, _, lowered, err := parseStaticSource(src)
	if err != nil || !lowered || f == nil {
		return summary
	}
	e := &extractor{importValues: imports}
	e.collectParameterScopes(f)
	e.collectLexicalBindings(f)
	e.invalidateObjectAliases(f)
	e.collectModuleBindings(f)
	summary.Dependencies = moduleDependencies(e)
	constants := map[*lexicalBinding]bool{}
	exportObject := ""
	for _, statement := range f.Body {
		expression, ok := statement.(*ast.ExpressionStatement)
		if !ok {
			continue
		}
		assignment, ok := expression.Expression.(*ast.AssignExpression)
		if !ok {
			continue
		}
		left, ok := assignment.Left.(*ast.DotExpression)
		if !ok {
			continue
		}
		owner, ok := left.Left.(*ast.Identifier)
		if !ok || owner.Name.String() != "module" || left.Identifier.Name.String() != "exports" {
			continue
		}
		call, ok := assignment.Right.(*ast.CallExpression)
		if !ok || len(call.ArgumentList) != 1 {
			return summary
		}
		helper, ok := call.Callee.(*ast.Identifier)
		if !ok || !strings.HasPrefix(helper.Name.String(), "__toCommonJS") {
			return summary
		}
		target, ok := call.ArgumentList[0].(*ast.Identifier)
		if !ok || exportObject != "" {
			return summary
		}
		exportObject = target.Name.String()
	}
	if exportObject == "" {
		return summary
	}
	for _, statement := range f.Body {
		if decl, ok := statement.(*ast.LexicalDeclaration); ok && decl.Token == token.CONST {
			for _, b := range decl.List {
				if id, ok := b.Target.(*ast.Identifier); ok {
					constants[e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))] = true
				}
			}
		}
	}
	for _, statement := range f.Body {
		expression, ok := statement.(*ast.ExpressionStatement)
		if !ok {
			continue
		}
		call, ok := expression.Expression.(*ast.CallExpression)
		if !ok || len(call.ArgumentList) != 2 {
			continue
		}
		id, ok := call.Callee.(*ast.Identifier)
		if !ok || !strings.HasPrefix(id.Name.String(), "__export") {
			continue
		}
		target, ok := call.ArgumentList[0].(*ast.Identifier)
		if !ok || target.Name.String() != exportObject {
			continue
		}
		object, ok := call.ArgumentList[1].(*ast.ObjectLiteral)
		if !ok {
			continue
		}
		for _, property := range object.Value {
			pair, ok := property.(*ast.PropertyKeyed)
			if !ok || pair.Computed {
				continue
			}
			getter, ok := pair.Value.(*ast.ArrowFunctionLiteral)
			if !ok {
				continue
			}
			body, ok := getter.Body.(*ast.ExpressionBody)
			if !ok {
				continue
			}
			var value string
			var certain bool
			switch expr := body.Expression.(type) {
			case *ast.Identifier:
				b := e.lexicalBindingAt(expr.Name.String(), int(expr.Idx0()))
				if b == nil || b.invalid || !constants[b] {
					continue
				}
				value, certain = e.primitiveExport(b.init, constants, 0)
			case *ast.DotExpression:
				value, certain = e.importedConstant(expr)
			}
			name := keyName(pair.Key)
			if certain && name != "" && len(value) <= 4096 && len(out) < 256 {
				out[name] = value
			}
		}
	}
	return summary
}

// Evaluate only bounded, side-effect-free string syntax. In particular, do not
// invoke the broader request evaluator for export summaries.
func (e *extractor) primitiveExport(expression ast.Expression, constants map[*lexicalBinding]bool, depth int) (string, bool) {
	if expression == nil || depth >= 8 {
		return "", false
	}
	switch n := expression.(type) {
	case *ast.StringLiteral:
		value := n.Value.String()
		return value, len(value) <= 4096
	case *ast.Identifier:
		b := e.lexicalBindingAt(n.Name.String(), int(n.Idx0()))
		if b == nil || b.invalid || !constants[b] || b.index > int(n.Idx0()) {
			return "", false
		}
		return e.primitiveExport(b.init, constants, depth+1)
	case *ast.DotExpression:
		return e.importedConstant(n)
	case *ast.BinaryExpression:
		if n.Operator != token.PLUS {
			return "", false
		}
		left, lok := e.primitiveExport(n.Left, constants, depth+1)
		right, rok := e.primitiveExport(n.Right, constants, depth+1)
		if !lok || !rok || len(left)+len(right) > 4096 {
			return "", false
		}
		return left + right, true
	case *ast.TemplateLiteral:
		var out strings.Builder
		for i, element := range n.Elements {
			if element != nil {
				if out.Len()+len(element.Literal) > 4096 {
					return "", false
				}
				out.WriteString(element.Literal)
			}
			if i < len(n.Expressions) {
				value, ok := e.primitiveExport(n.Expressions[i], constants, depth+1)
				if !ok || out.Len()+len(value) > 4096 {
					return "", false
				}
				out.WriteString(value)
			}
		}
		return out.String(), true
	}
	return "", false
}
