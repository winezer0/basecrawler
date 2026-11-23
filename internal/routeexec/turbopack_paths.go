package routeexec

import (
	"net/url"
	"reflect"
	"strings"

	"github.com/dop251/goja"
	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
)

// Read the framework's emitted runtime constant, never assume /_next/ or
// manufacture paths from arbitrary chunk filenames. Unknown runtime shapes
// and conflicting runtime bases remain unresolved.
func observedTurboBase(vm *goja.Runtime, root *url.URL, modules map[string][]byte) *url.URL {
	if root == nil {
		return nil
	}
	bases := map[string]bool{}
	suffixes := map[string]bool{}
	for source, body := range modules {
		u, err := url.Parse(source)
		if err != nil || u.Scheme != root.Scheme || u.Host != root.Host || u.User != nil ||
			!strings.Contains(string(body), "registerChunk") || !strings.Contains(string(body), "TURBOPACK_CHUNK_BASE_PATH") {
			continue
		}
		program, err := parser.ParseFile(nil, source, body, 0)
		if err != nil {
			continue
		}
		budget := 100000
		matched := false
		walkTurboAST(reflect.ValueOf(program), 0, &budget, func(expr *ast.ConditionalExpression) {
			if !turboBaseGuard(expr.Test) {
				return
			}
			name, ok := expr.Consequent.(*ast.Identifier)
			fallback, literal := expr.Alternate.(*ast.StringLiteral)
			if ok && literal && name.Name.String() == "TURBOPACK_CHUNK_BASE_PATH" {
				bases[fallback.Value.String()] = true
				matched = true
			}
		})
		if budget <= 0 {
			return nil
		}
		if matched {
			suffixes[u.RawQuery] = true
		}
	}
	if len(bases) != 1 || len(suffixes) != 1 {
		return nil
	}
	var path string
	for path = range bases {
	}
	if override := vm.Get("TURBOPACK_CHUNK_BASE_PATH"); override != nil {
		if value, ok := override.Export().(string); ok {
			path = value
		}
	}
	ref, err := url.Parse(path)
	if err != nil || path == "" || !strings.HasSuffix(ref.Path, "/") || ref.RawQuery != "" || ref.Fragment != "" || ref.User != nil {
		return nil
	}
	base := root.ResolveReference(ref)
	if base.Scheme != root.Scheme || base.Host != root.Host {
		return nil
	}
	for base.RawQuery = range suffixes {
	}
	if override := vm.Get("TURBOPACK_ASSET_SUFFIX"); override != nil && !goja.IsUndefined(override) && !goja.IsNull(override) {
		suffix, ok := override.Export().(string)
		if !ok || (suffix != "" && !strings.HasPrefix(suffix, "?")) || strings.Contains(suffix, "#") {
			return nil
		}
		base.RawQuery = strings.TrimPrefix(suffix, "?")
	}
	return base
}

func observedTurboChunkURL(base *url.URL, path string) string {
	// The actual runtime encodes non-URI-safe characters per path segment.
	// Defer unsupported names rather than confuse a filename's '?' with a query.
	for _, char := range path {
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || strings.ContainsRune("-_.!~*'()/", char)) {
			return ""
		}
	}
	result := *base
	result.Path += path
	result.RawPath = ""
	return result.String()
}

func turboBaseGuard(expr ast.Expression) bool {
	test, ok := expr.(*ast.BinaryExpression)
	if !ok || (test.Operator.String() != "===" && test.Operator.String() != "==") {
		return false
	}
	match := func(a, b ast.Expression) bool {
		unary, ok := a.(*ast.UnaryExpression)
		literal, stringOK := b.(*ast.StringLiteral)
		if !ok || !stringOK || unary.Operator.String() != "typeof" || literal.Value.String() != "string" {
			return false
		}
		name, ok := unary.Operand.(*ast.Identifier)
		return ok && name.Name.String() == "TURBOPACK_CHUNK_BASE_PATH"
	}
	return match(test.Left, test.Right) || match(test.Right, test.Left)
}

// Goja has no public AST visitor. Traverse only AST-owned structures and slices;
// file metadata, scopes and other pointer graphs are deliberately excluded.
func walkTurboAST(value reflect.Value, depth int, budget *int, visit func(*ast.ConditionalExpression)) {
	if depth > 256 {
		*budget = 0
		return
	}
	if !value.IsValid() || *budget <= 0 {
		return
	}
	*budget--
	switch value.Kind() {
	case reflect.Interface, reflect.Pointer:
		if !value.IsNil() {
			if value.CanInterface() {
				if expr, ok := value.Interface().(*ast.ConditionalExpression); ok {
					visit(expr)
				}
			}
			walkTurboAST(value.Elem(), depth+1, budget, visit)
		}
	case reflect.Struct:
		if value.Type().PkgPath() == "github.com/dop251/goja/ast" {
			for i := 0; i < value.NumField(); i++ {
				walkTurboAST(value.Field(i), depth+1, budget, visit)
			}
		}
	case reflect.Slice:
		for i := 0; i < value.Len() && *budget > 0; i++ {
			walkTurboAST(value.Index(i), depth+1, budget, visit)
		}
	}
}
