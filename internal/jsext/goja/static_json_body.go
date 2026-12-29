package goja

import (
	"encoding/json"
	"math"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/token"

	"github.com/winezer0/basecrawler/internal/jsext"
)

const (
	maxStaticJSONBody  = 64 << 10
	maxStaticJSONTotal = 256 << 10
)

// staticJSONBody reports only a source-level JSON contract. It does not run
// stringify, assert that a branch executes, or feed the observed-body replay path.
func (e *extractor) staticJSONBody(call *ast.CallExpression, method, evidence string) *string {
	obj, name := calleeOf(call.Callee)
	if name != "fetch" || obj != "" && !globalObject(obj) || evidence != jsext.EvidenceCall ||
		method == "" || method == "GET" || method == "HEAD" || len(call.ArgumentList) != 2 ||
		e.staticBodyBytes >= maxStaticJSONTotal {
		return nil
	}
	// Aliases and escaped options are not sufficient proof of current values.
	options, ok := call.ArgumentList[1].(*ast.ObjectLiteral)
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	for _, property := range options.Value {
		p, ok := property.(*ast.PropertyKeyed)
		if !ok || p.Computed || p.Kind != ast.PropertyKindValue {
			return nil
		}
		key := keyName(p.Key)
		if key == "" || seen[key] {
			return nil
		}
		seen[key] = true
		if key != "body" {
			budget := literalJSONBudget{nodes: 1024, bytes: maxStaticJSONBody}
			if _, known := literalJSONValue(p.Value, 0, &budget); !known {
				return nil
			}
		}
	}
	body := e.objField(options, "body")
	var data []byte
	if literal, ok := body.(*ast.StringLiteral); ok {
		text := literal.Value.String()
		if len(text) > maxStaticJSONBody || !json.Valid([]byte(text)) {
			return nil
		}
		data = []byte(text)
	} else {
		stringify, ok := body.(*ast.CallExpression)
		if !ok || len(stringify.ArgumentList) != 1 {
			return nil
		}
		member, ok := stringify.Callee.(*ast.DotExpression)
		if !ok || member.Identifier.Name.String() != "stringify" {
			return nil
		}
		id, ok := member.Left.(*ast.Identifier)
		if !ok || id.Name.String() != "JSON" || e.damaged["JSON"] ||
			e.lexicalBindingAt("JSON", int(id.Idx0())) != nil || !e.unmodifiedJSONBuiltin() {
			return nil
		}
		budget := literalJSONBudget{nodes: 1024, bytes: maxStaticJSONBody}
		value, known := literalJSONValue(stringify.ArgumentList[0], 0, &budget)
		if !known {
			return nil
		}
		var err error
		data, err = json.Marshal(value)
		if err != nil {
			return nil
		}
	}
	if len(data) > maxStaticJSONBody || e.staticBodyBytes+len(data) > maxStaticJSONTotal {
		return nil
	}
	e.staticBodyBytes += len(data)
	text := string(data)
	return &text
}

// Builtin aliases, writes and escaping JSON references can change stringify.
// Index once per extraction rather than walking a bundle for every request.
func (e *extractor) unmodifiedJSONBuiltin() bool {
	if e.jsonBuiltinSafe != nil {
		return *e.jsonBuiltinSafe
	}
	safe := true
	allowed := map[int]bool{}
	walk(e.program, func(n any) {
		if call, ok := n.(*ast.CallExpression); ok {
			if member, ok := call.Callee.(*ast.DotExpression); ok {
				if id, ok := member.Left.(*ast.Identifier); ok && id.Name.String() == "JSON" &&
					(member.Identifier.Name.String() == "stringify" || member.Identifier.Name.String() == "parse") {
					allowed[int(id.Idx0())] = true
				}
			}
		}
	})
	walk(e.program, func(n any) {
		switch v := n.(type) {
		case *ast.Identifier:
			if v.Name.String() == "JSON" && !allowed[int(v.Idx0())] {
				safe = false
			}
		case *ast.AssignExpression:
			if root := rootIdentifier(v.Left); root != nil {
				name := root.Name.String()
				if name == "JSON" || name == "Object" || name == "Array" {
					safe = false
				}
				if globalObject(name) {
					safe = false
				}
			}
		}
	})
	e.jsonBuiltinSafe = &safe
	return safe
}

type literalJSONBudget struct{ nodes, bytes int }

// Only literal JSON values are supported: no identifiers, calls, getters,
// spreads, computed keys, prototype setters, replacers or partial objects.
func literalJSONValue(expression ast.Expression, depth int, budget *literalJSONBudget) (any, bool) {
	budget.nodes--
	if depth > 12 || budget.nodes < 0 || budget.bytes < 0 {
		return nil, false
	}
	switch v := expression.(type) {
	case *ast.NullLiteral:
		return nil, true
	case *ast.BooleanLiteral:
		return v.Value, true
	case *ast.StringLiteral:
		text := v.Value.String()
		budget.bytes -= len(text)
		return text, budget.bytes >= 0
	case *ast.NumberLiteral:
		var value float64
		switch number := v.Value.(type) {
		case int64:
			value = float64(number)
		case float64:
			value = number
		default:
			return nil, false
		}
		if value == 0 {
			value = 0 // JSON.stringify normalizes negative zero.
		}
		return value, !math.IsInf(value, 0) && !math.IsNaN(value)
	case *ast.UnaryExpression:
		if v.Operator != token.MINUS {
			return nil, false
		}
		value, known := literalJSONValue(v.Operand, depth+1, budget)
		number, ok := value.(float64)
		if !known || !ok {
			return nil, false
		}
		if number == 0 {
			return float64(0), true
		}
		return -number, true
	case *ast.ArrayLiteral:
		if len(v.Value) > budget.nodes {
			return nil, false
		}
		values := make([]any, 0, len(v.Value))
		for _, item := range v.Value {
			value, known := literalJSONValue(item, depth+1, budget)
			if !known {
				return nil, false
			}
			values = append(values, value)
		}
		return values, true
	case *ast.ObjectLiteral:
		if len(v.Value) > budget.nodes {
			return nil, false
		}
		values := make(map[string]any, len(v.Value))
		for _, property := range v.Value {
			p, ok := property.(*ast.PropertyKeyed)
			if !ok || p.Computed || p.Kind != ast.PropertyKindValue {
				return nil, false
			}
			key := keyName(p.Key)
			if key == "__proto__" || key == "toJSON" || key == "" {
				return nil, false
			}
			if _, duplicate := values[key]; duplicate {
				return nil, false
			}
			budget.bytes -= len(key)
			value, known := literalJSONValue(p.Value, depth+1, budget)
			if !known {
				return nil, false
			}
			values[key] = value
		}
		return values, true
	}
	return nil, false
}
