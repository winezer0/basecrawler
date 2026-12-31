package goja

import (
	"net/url"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsext"
)

func (e *extractor) jqueryData(call *ast.CallExpression) ast.Expression {
	_, name := calleeOf(call.Callee)
	if strings.EqualFold(name, "ajax") && len(call.ArgumentList) == 1 {
		return e.objField(call.ArgumentList[0], "data")
	}
	if (strings.EqualFold(name, "get") || strings.EqualFold(name, "getjson")) && len(call.ArgumentList) > 1 {
		return call.ArgumentList[1]
	}
	return nil
}

func (e *extractor) jqueryRequest(req jsext.Request, call *ast.CallExpression, values map[*lexicalBinding]ast.Expression) jsext.Request {
	obj, name := calleeOf(call.Callee)
	data := e.jqueryData(call)
	if obj != "$" && obj != "jQuery" {
		return req
	}
	if strings.EqualFold(name, "ajax") {
		if len(call.ArgumentList) == 1 {
			if input := e.objField(call.ArgumentList[0], "url"); input != nil {
				if e.jqueryInputs == nil {
					e.jqueryInputs = map[int]bool{}
				}
				e.jqueryInputs[int(input.Idx0())] = true
			}
		}
		if !e.jqueryAjaxMethodKnown(call) {
			req.Method = ""
			req.Evidence = jsext.EvidenceCallCandidate
			req.Confidence = "clue"
			req.Conditional = true
			return req
		}
	}
	if req.Method != "GET" {
		return req
	}
	if e.lexicalBindingAt(obj, int(call.Idx0())) != nil || !e.jqueryDefaultsSafe() {
		req.Method = ""
		req.Evidence = jsext.EvidenceCallCandidate
		req.Confidence = "clue"
		req.Conditional = true
		return req
	}
	if data == nil {
		return req
	}
	switch data.(type) {
	case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral, *ast.NullLiteral:
		return req
	}
	if record, ok := e.objectLiteral(data).(*ast.ObjectLiteral); ok && len(record.Value) == 0 {
		return req
	}
	input := call.ArgumentList[0]
	if strings.EqualFold(name, "ajax") {
		input = e.objField(input, "url")
	}
	if input != nil {
		if e.jqueryInputs == nil {
			e.jqueryInputs = map[int]bool{}
		}
		e.jqueryInputs[int(input.Idx0())] = true
	}
	resolved := e.jqueryQueryURL(call, req.URL, req.Method, values)
	if resolved == req.URL {
		req.Confidence = "clue"
		req.Kind = base.KindUnresolvedQuery
		req.Conditional = true
		return req
	}
	if _, known := e.eval(input); known {
		req.Confidence = jsext.Certain
	}
	req.URL = resolved
	if req.Kind == base.KindUnresolvedQuery {
		req.Kind = ""
	}
	return req
}

func (e *extractor) jqueryAjaxMethodKnown(call *ast.CallExpression) bool {
	if len(call.ArgumentList) != 1 {
		return false
	}
	for _, name := range []string{"method", "type"} {
		if value := e.objField(call.ArgumentList[0], name); value != nil {
			literal, ok := value.(*ast.StringLiteral)
			if !ok {
				return false
			}
			method := literal.Value.String()
			if method == "" {
				continue
			}
			return jsext.IsHTTPVerb(method)
		}
	}
	return true
}

// Preserve a request contract, not execution: only primitive, fully known data
// is serialized. Existing scope, alias and query-value proofs remain authoritative.
func (e *extractor) jqueryQueryURL(call *ast.CallExpression, raw, method string, values map[*lexicalBinding]ast.Expression) string {
	obj, name := calleeOf(call.Callee)
	if method != "GET" || (obj != "$" && obj != "jQuery") || e.lexicalBindingAt(obj, int(call.Idx0())) != nil || !e.jqueryDefaultsSafe() {
		return raw
	}
	var data ast.Expression
	switch strings.ToLower(name) {
	case "get", "getjson":
		if len(call.ArgumentList) > 1 {
			data = call.ArgumentList[1]
		}
	case "ajax":
		if len(call.ArgumentList) != 1 {
			return raw
		}
		options := call.ArgumentList[0]
		if v := e.objField(options, "processData"); v != nil {
			if b, ok := v.(*ast.BooleanLiteral); !ok || !b.Value {
				return raw
			}
		}
		if v := e.objField(options, "dataType"); v != nil {
			if s, ok := v.(*ast.StringLiteral); !ok || strings.ToLower(s.Value.String()) != "json" {
				return raw
			}
		}
		data = e.objField(options, "data")
	default:
		return raw
	}
	if id, ok := data.(*ast.Identifier); ok {
		b := e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))
		if b == nil || b.invalid {
			return raw
		}
		for _, at := range e.indexLocalRequests().uses[b] {
			if at != b.index && at != int(id.Idx0()) {
				return raw
			}
		}
	}
	record, ok := e.objectLiteral(data).(*ast.ObjectLiteral)
	if !ok || len(record.Value) > 128 {
		return raw
	}
	pairs := []string{}
	seen := map[string]bool{}
	for _, property := range record.Value {
		var key string
		var value ast.Expression
		switch p := property.(type) {
		case *ast.PropertyKeyed:
			if p.Computed || p.Kind != ast.PropertyKindValue {
				return raw
			}
			key = keyName(p.Key)
			value = p.Value
		case *ast.PropertyShort:
			key = p.Name.Name.String()
			value = &p.Name
		default:
			return raw
		}
		if key == "" || key == "__proto__" || seen[key] {
			return raw
		}
		seen[key] = true
		if id, ok := value.(*ast.Identifier); ok {
			if bound := values[e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))]; bound != nil {
				value = bound
			}
		}
		text, known := e.queryValue(value)
		if _, null := e.objectLiteral(value).(*ast.NullLiteral); null {
			text, known = "", true
		}
		if !known {
			return raw
		}
		pairs = append(pairs, jqueryQueryComponent(key)+"="+jqueryQueryComponent(text))
	}
	if len(pairs) == 0 {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" {
		return raw
	}
	encoded := strings.Join(pairs, "&")
	if len(raw)+len(encoded) > 8192 {
		return raw
	}
	if u.RawQuery != "" {
		u.RawQuery += "&"
	}
	u.RawQuery += encoded
	u.Fragment = ""
	return u.String()
}

func jqueryQueryComponent(value string) string {
	return strings.NewReplacer("%7E", "~", "%21", "!", "%27", "'", "%28", "(", "%29", ")").Replace(queryComponent(value))
}

func (e *extractor) jqueryDefaultsSafe() bool {
	if e.jquerySafe != nil {
		return *e.jquerySafe
	}
	safe := true
	walk(e.program, func(n any) {
		var target ast.Expression
		switch v := n.(type) {
		case *ast.AssignExpression:
			target = v.Left
		case *ast.UnaryExpression:
			if v.Operator.String() == "delete" {
				target = v.Operand
			}
		case *ast.CallExpression:
			obj, name := calleeOf(v.Callee)
			if obj == "" && name == "eval" || (obj == "$" || obj == "jQuery") && name == "globalEval" {
				safe = false
			}
			if (obj == "$" || obj == "jQuery") && (name == "ajaxSetup" || name == "ajaxPrefilter") {
				safe = false
			}
			if obj == "Object" && (name == "assign" || name == "defineProperty" || name == "defineProperties" || name == "setPrototypeOf") && len(v.ArgumentList) > 0 {
				if id := rootIdentifier(v.ArgumentList[0]); id != nil && (id.Name.String() == "$" || id.Name.String() == "jQuery") {
					safe = false
				}
			}
		}
		if id := rootIdentifier(target); id != nil && (id.Name.String() == "$" || id.Name.String() == "jQuery") {
			safe = false
		}
	})
	e.jquerySafe = &safe
	return safe
}
