package goja

import (
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/dop251/goja/ast"
)

const maxConstantString = 8192

func (e *extractor) constantCall(call *ast.CallExpression) (string, bool) {
	member, ok := call.Callee.(*ast.DotExpression)
	if !ok {
		return "EXPR", false
	}
	name := member.Identifier.Name.String()
	args := call.ArgumentList
	switch name {
	case "concat":
		base, certain := e.eval(member.Left)
		if len(base) > maxConstantString {
			return "EXPR", false
		}
		var out strings.Builder
		out.WriteString(base)
		for _, arg := range args {
			part, known := e.eval(arg)
			if out.Len()+len(part) > maxConstantString {
				return "EXPR", false
			}
			out.WriteString(part)
			certain = certain && known
		}
		return out.String(), certain
	case "fromCharCode":
		id, ok := member.Left.(*ast.Identifier)
		if !ok || id.Name.String() != "String" || e.damaged["String"] || e.lexicalBindingAt("String", int(call.Idx0())) != nil || len(args) == 0 || len(args) > maxConstantString {
			return "EXPR", false
		}
		units := make([]uint16, 0, len(args))
		for _, arg := range args {
			number, ok := arg.(*ast.NumberLiteral)
			if !ok {
				return "EXPR", false
			}
			n, err := strconv.ParseInt(number.Literal, 0, 32)
			if err != nil || n < 0 || n > 65535 {
				return "EXPR", false
			}
			units = append(units, uint16(n))
		}
		return string(utf16.Decode(units)), true
	case "join":
		array, ok := member.Left.(*ast.ArrayLiteral)
		if !ok {
			return "EXPR", false
		}
		separator := ","
		if len(args) > 0 {
			var known bool
			separator, known = e.eval(args[0])
			if !known {
				return "EXPR", false
			}
		}
		parts := make([]string, 0, len(array.Value))
		size := 0
		for _, item := range array.Value {
			part, known := e.eval(item)
			if !known {
				return "EXPR", false
			}
			size += len(part) + len(separator)
			if size > maxConstantString {
				return "EXPR", false
			}
			parts = append(parts, part)
		}
		return strings.Join(parts, separator), true
	}
	return "EXPR", false
}
