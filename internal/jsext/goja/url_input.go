package goja

import (
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsext"
)

type staticQueryPair struct {
	key, value string
	certain    bool
}

// Identify the object shape even if mutation invalidated generic evaluation.
// A failed proof must not fall back to sending the constructor's stale URL.
func (e *extractor) urlObjectInput(value ast.Expression) bool {
	if member, ok := value.(*ast.DotExpression); ok && member.Identifier.Name.String() == "href" {
		value = member.Left
	}
	if constructor, ok := value.(*ast.NewExpression); ok {
		obj, name := calleeOf(constructor.Callee)
		return jsext.IsURLConstructor(obj, name)
	}
	if _, ok := value.(*ast.Identifier); !ok {
		return false
	}
	seen := map[*lexicalBinding]bool{}
	for depth := 0; depth < 32; depth++ {
		if id, ok := value.(*ast.Identifier); ok {
			b := e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))
			if b == nil || b.init == nil || seen[b] {
				return false
			}
			seen[b] = true
			value = b.init
			continue
		}
		constructor, ok := value.(*ast.NewExpression)
		if !ok {
			return false
		}
		obj, name := calleeOf(constructor.Callee)
		return jsext.IsURLConstructor(obj, name)
	}
	return false
}

func queryComponent(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(url.QueryEscape(value), "~", "%7E"), "%2A", "*")
}

func (e *extractor) queryValue(value ast.Expression) (string, bool) {
	value = e.objectLiteral(value)
	switch v := value.(type) {
	case *ast.StringLiteral:
		return v.Value.String(), true
	case *ast.NumberLiteral:
		switch n := v.Value.(type) {
		case int64:
			if n >= -9007199254740991 && n <= 9007199254740991 {
				return strconv.FormatInt(n, 10), true
			}
		case float64:
			if math.Abs(n) <= 9007199254740991 && math.Trunc(n) == n {
				return strconv.FormatInt(int64(n), 10), true
			}
		}
		return "EXPR", false
	case *ast.BooleanLiteral:
		return strconv.FormatBool(v.Value), true
	case *ast.NullLiteral:
		return "null", true
	default:
		return "EXPR", false
	}
}

// Resolve only a bounded, unescaped URL builder in one straight-line block.
// Unknown values remain explicit templates; an unknown base is not invented.
func (e *extractor) staticURLInput(call *ast.CallExpression) (jsext.Request, bool) {
	none := jsext.Request{}
	obj, name := calleeOf(call.Callee)
	if e.damaged[name] || (obj == "" && e.lexicalBindingAt(name, int(call.Idx0())) != nil) || (obj != "" && (e.damaged[obj] || e.lexicalBindingAt(obj, int(call.Idx0())) != nil)) {
		return none, false
	}
	value := call.ArgumentList[0]
	if member, ok := value.(*ast.DotExpression); ok {
		if member.Identifier.Name.String() != "href" {
			return none, false
		}
		value = member.Left
	}
	var id *ast.Identifier
	constructor, inline := value.(*ast.NewExpression)
	if !inline {
		var ok bool
		id, ok = value.(*ast.Identifier)
		if !ok {
			return none, false
		}
		b := e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))
		if b == nil || e.damaged[id.Name.String()] || b.index >= int(id.Idx0()) {
			return none, false
		}
		constructor, ok = b.init.(*ast.NewExpression)
		if !ok || e.indexLocalRequests().modified["URLSearchParams"] {
			return none, false
		}
	}
	target, ok := e.requestURLConstructor(constructor)
	if !ok || id != nil && !target.certain {
		return none, false
	}
	u := target.url
	raw := u.String()
	var steps []*ast.CallExpression
	if id != nil {
		steps, ok = e.localBuilderCalls(id, constructor, func(step *ast.CallExpression) *ast.Identifier {
			member, ok := step.Callee.(*ast.DotExpression)
			if !ok || (member.Identifier.Name.String() != "set" && member.Identifier.Name.String() != "append") {
				return nil
			}
			params, ok := member.Left.(*ast.DotExpression)
			if !ok || params.Identifier.Name.String() != "searchParams" {
				return nil
			}
			ref, _ := params.Left.(*ast.Identifier)
			return ref
		})
		if !ok {
			return none, false
		}
	}
	if len(steps) == 0 {
		request, ok := e.urlFetchRequest(call, raw, target.certain, jsext.URLQueryParams(raw))
		if !target.certain {
			request.Kind = ""
		} // Path uncertainty is not a query-builder failure.
		return constructorRequestKind(request, target.kind), ok
	}
	var pairs []staticQueryPair
	for _, part := range strings.Split(u.RawQuery, "&") {
		if part == "" {
			continue
		}
		key, value, _ := strings.Cut(part, "=")
		k, err := url.QueryUnescape(key)
		if err != nil {
			return none, false
		}
		v, err := url.QueryUnescape(value)
		if err != nil {
			return none, false
		}
		pairs = append(pairs, staticQueryPair{k, v, true})
	}
	unprovenConversion := false
	for _, step := range steps {
		if len(step.ArgumentList) != 2 {
			return none, false
		}
		key, keyKnown := e.eval(step.ArgumentList[0])
		if !keyKnown || len(key) > 4096 {
			return none, false
		}
		v, vKnown := e.queryValue(step.ArgumentList[1])
		if !vKnown {
			v = "EXPR"
			unprovenConversion = true
		}
		if len(v) > 4096 {
			return none, false
		}
		_, method := calleeOf(step.Callee)
		found := false
		if method == "set" {
			var updated []staticQueryPair
			for _, pair := range pairs {
				if pair.key != key {
					updated = append(updated, pair)
				} else if !found {
					updated = append(updated, staticQueryPair{key, v, vKnown})
					found = true
				}
			}
			pairs = updated
		}
		if !found {
			pairs = append(pairs, staticQueryPair{key, v, vKnown})
		}
		if len(pairs) > 256 {
			return none, false
		}
	}
	var encoded []string
	var names []string
	allKnown := !unprovenConversion
	for _, pair := range pairs {
		encoded = append(encoded, queryComponent(pair.key)+"="+queryComponent(pair.value))
		names = jsext.AddParam(names, pair.key)
		allKnown = allKnown && pair.certain
	}
	u.RawQuery = strings.Join(encoded, "&")
	raw = u.String()
	if len(raw) > 8192 {
		return none, false
	}
	request, ok := e.urlFetchRequest(call, raw, allKnown, names)
	return constructorRequestKind(request, target.kind), ok
}

func (e *extractor) urlFetchRequest(call *ast.CallExpression, raw string, allKnown bool, names []string) (jsext.Request, bool) {
	obj, name := calleeOf(call.Callee)
	if len(call.ArgumentList) > 1 && !e.fetchOptionsSafe(call.ArgumentList[1]) {
		request := jsext.Request{URL: raw, QueryParams: names, Confidence: "clue", Evidence: jsext.EvidenceCall}
		if !allKnown {
			request.Confidence = jsext.Template
			request.Kind = base.KindUnresolvedQuery
		}
		return request, true
	}
	request := e.resolvedCallRequest(call, raw, allKnown, e.methodOf(obj, name, call.ArgumentList), jsext.EvidenceCall)
	for _, name := range names {
		request.QueryParams = jsext.AddParam(request.QueryParams, name)
	}
	if !allKnown {
		request.Kind = base.KindUnresolvedQuery
	}
	return request, true
}

func constructorRequestKind(request jsext.Request, kind string) jsext.Request {
	if kind == base.KindUnresolvedOrigin {
		request.Kind, request.Confidence = kind, "clue"
	} else if request.Kind == "" {
		request.Kind = kind
	}
	return request
}
