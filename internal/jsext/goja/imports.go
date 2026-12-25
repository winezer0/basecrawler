package goja

import (
	"strings"

	"github.com/dop251/goja/ast"

	"github.com/winezer0/basecrawler/internal/jsext"
)

type moduleBinding struct {
	path    string
	binding *lexicalBinding
}

func httpModule(path string) bool {
	for _, hint := range []string{"axios", "http", "request", "fetch", "api", "superagent", "client"} {
		if strings.Contains(strings.ToLower(path), hint) {
			return true
		}
	}
	return false
}
func requiredModule(value ast.Expression) string {
	call, ok := value.(*ast.CallExpression)
	if !ok || len(call.ArgumentList) == 0 {
		return ""
	}
	obj, name := calleeOf(call.Callee)
	if obj == "" && name == "require" {
		if s, ok := call.ArgumentList[0].(*ast.StringLiteral); ok {
			return s.Value.String()
		}
	}
	if obj == "" && strings.HasPrefix(name, "__toESM") {
		return requiredModule(call.ArgumentList[0])
	}
	return ""
}
func (e *extractor) collectModuleBindings(root ast.Node) {
	e.modules = map[string]moduleBinding{}
	e.walkStatic(root, func(n any) {
		binding, ok := n.(*ast.Binding)
		if !ok {
			return
		}
		id, ok := binding.Target.(*ast.Identifier)
		if !ok {
			return
		}
		path := requiredModule(binding.Initializer)
		if path == "" {
			return
		}
		if e.lexicalBindingAt("require", int(binding.Idx0())) != nil {
			return
		}
		e.modules[id.Name.String()] = moduleBinding{path: path, binding: e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))}
	})
}
func (e *extractor) collectModuleReferences(root ast.Node) {
	e.walkStatic(root, func(n any) {
		call, ok := n.(*ast.CallExpression)
		if !ok {
			return
		}
		obj, name := calleeOf(call.Callee)
		if obj != "" || name != "require" || len(call.ArgumentList) == 0 || e.lexicalBindingAt("require", int(call.Idx0())) != nil {
			return
		}
		raw, certain := e.eval(call.ArgumentList[0])
		if urlLike(raw) {
			confidence := jsext.Certain
			if !certain {
				confidence = jsext.Template
			}
			e.out = append(e.out, jsext.Request{URL: raw, Method: "GET", Kind: "chunk", Evidence: jsext.EvidenceModule, Confidence: confidence})
		}
	})
}
