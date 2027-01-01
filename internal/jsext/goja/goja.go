// Package goja extracts request evidence using static Goja AST analysis.
// ESM and JSX use esbuild lowering; extraction never executes source code.
package goja

import (
	"errors"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/token"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsext"
)

// httpVerbs 只在能确定是 HTTP 客户端的对象上才使用，避免把普通 get() 误判成 GET。
var httpVerbs = map[string]string{
	"get": "GET", "post": "POST", "put": "PUT",
	"delete": "DELETE", "patch": "PATCH", "head": "HEAD", "options": "OPTIONS",
}

// 被视为 HTTP 客户端的接收者名称。
var httpClients = map[string]bool{
	"axios": true, "$": true, "jQuery": true,
	"http": true, "request": true, "client": true, "api": true, "req": true,
}

// Extract 解析 JS 源码并返回请求候选。解析失败时返回 error，由调用方决定是否回退正则。
func Extract(src []byte) ([]jsext.Request, error) {
	requests, _, err := ExtractWithConstraints(src)
	return requests, err
}

// ExtractWithConstraints also exposes proven dead source ranges for the
// companion parser. Unknown conditions never produce a pruning constraint.
func ExtractWithConstraints(src []byte) ([]jsext.Request, []jsext.ByteRange, error) {
	return extractWithImports(src, nil)
}

func extractWithImports(src []byte, imports map[string]map[string]string) ([]jsext.Request, []jsext.ByteRange, error) {
	original := src
	f, prepared, lowered, parseErr := parseStaticSource(src)
	if f == nil {
		return recoverLiteralClues(original), nil, parseErr
	}
	src = prepared
	e := &extractor{
		program:     f,
		prefixVars:  map[string]bool{},
		httpClients: map[string]bool{}, clientBases: map[string]string{}, unknownBases: map[string]bool{},
	}
	if lowered {
		e.importValues = imports
	}
	if len(f.Body) == 0 {
		e.collectComments(src)
		return jsext.Dedup(e.out), nil, parseErr
	}
	var problem *AnalysisError
	if errors.As(parseErr, &problem) {
		e.damaged = map[string]bool{}
		for _, name := range problem.Damaged {
			e.damaged[name] = true
		}
	}
	e.collectParameterScopes(f)
	e.collectLexicalBindings(f)
	for _, scope := range e.lexicalScopes {
		for name, b := range scope.bindings {
			if e.damaged[name] {
				b.invalid = true
			}
		}
	}
	e.invalidateObjectAliases(f)
	e.collectModuleBindings(f)
	e.collectDeadBranches(f)
	invocationErr := e.collectFunctionInvocations(f)
	e.collectScopedURLDefaults(f)
	e.collectHTTPClients(f)
	e.collectPrefixVars(f)
	e.xhrHeaders = e.collectXHRHeaders(f)
	e.collectCalls(f)
	e.collectJQueryContexts(f)
	e.collectDatasetRequests(f, src)
	e.collectBinaries(f)
	e.collectLiterals(f)
	e.collectComments(original)
	e.collectModuleReferences(f)
	e.out = append(e.out, e.documentWriteRefs...)
	ranges := make([]jsext.ByteRange, 0, len(e.deadRanges))
	for _, r := range e.deadRanges {
		ranges = append(ranges, jsext.ByteRange{Start: r.start - 1, End: r.end - 1})
	}
	if problem != nil && !problem.Recovered {
		for i := range e.out {
			e.out[i].Method = ""
			e.out[i].Confidence = "clue"
			e.out[i].Headers = nil
			e.out[i].BodyParams = nil
			e.out[i].JSONBodyParams = nil
			e.out[i].StaticRequestBody = nil
		}
	}
	if parseErr != nil {
		e.out = append(e.out, recoverLiteralClues(original)...)
	}
	if lowered {
		ranges = nil
	}
	return jsext.Dedup(e.out), ranges, errors.Join(parseErr, invocationErr)
}

type extractor struct {
	staticBodyBytes   int
	jsonBuiltinSafe   *bool
	jquerySafe        *bool
	jqueryInputs      map[int]bool
	documentWriteSafe *bool
	documentWriteHTML int
	documentWrites    int
	documentWriteRefs []jsext.Request
	localRequests     *localRequestIndex
	program           *ast.Program
	importValues      map[string]map[string]string
	damaged           map[string]bool
	modules           map[string]moduleBinding
	lexicalScopes     []lexicalScope
	deadRanges        []deadRange
	conditionalRanges []deadRange
	functionRanges    []deadRange
	evaluating        map[*lexicalBinding]bool
	// prefixVars 记录「被当作拼接前缀使用」的变量名。
	// var api = "/api/v3" 若后续出现 api + "/x"，它就是前缀而不是端点；
	// 反之 var ep = "/api/hidden/endpoint" 从未参与拼接，本身就是一个地址。
	prefixVars        map[string]bool
	httpClients       map[string]bool
	clientBases       map[string]string
	unknownBases      map[string]bool
	xhrHeaders        map[int]map[string]string
	out               []jsext.Request
	parameterScopes   []parameterScope
	scopedURLDefaults []scopedURLDefault
}

type scopedURLDefault struct {
	start, end, index int
	name, value       string
}

func (e *extractor) collectHTTPClients(root ast.Node) {
	capture := func(list []*ast.Binding) {
		for _, binding := range list {
			id, ok := binding.Target.(*ast.Identifier)
			if !ok || binding.Initializer == nil {
				continue
			}
			call, ok := binding.Initializer.(*ast.CallExpression)
			if !ok {
				continue
			}
			obj, name := calleeOf(call.Callee)
			if !strings.EqualFold(name, "create") || !e.isHTTPClient(obj) {
				continue
			}
			client := id.Name.String()
			e.httpClients[client] = true
			if len(call.ArgumentList) == 0 {
				continue
			}
			baseExpr := e.objField(call.ArgumentList[0], "baseURL")
			if baseExpr == nil {
				continue
			}
			if raw, certain := e.eval(baseExpr); certain && raw != "" {
				e.clientBases[client] = raw
			} else {
				e.unknownBases[client] = true
			}
		}
	}
	e.walkStatic(root, func(n any) {
		switch v := n.(type) {
		case *ast.VariableStatement:
			capture(v.List)
		case *ast.LexicalDeclaration:
			capture(v.List)
		}
	})
}

func (e *extractor) isHTTPClient(obj string) bool {
	if module, ok := e.modules[strings.Split(obj, ".")[0]]; ok {
		return httpModule(module.path)
	}
	return httpClients[obj] || e.httpClients[obj]
}

type parameterScope struct {
	start, end int
	names      map[string]bool
}

func (e *extractor) collectParameterScopes(root ast.Node) {
	e.walkStatic(root, func(n any) {
		var params *ast.ParameterList
		var node ast.Node
		switch v := n.(type) {
		case *ast.FunctionLiteral:
			params = v.ParameterList
			node = v
		case *ast.ArrowFunctionLiteral:
			params = v.ParameterList
			node = v
		default:
			return
		}
		if params == nil {
			return
		}
		names := map[string]bool{}
		for _, b := range params.List {
			walk(b.Target, func(x any) {
				if id, ok := x.(*ast.Identifier); ok {
					names[id.Name.String()] = true
				}
			})
		}
		if params.Rest != nil {
			walk(params.Rest, func(x any) {
				if id, ok := x.(*ast.Identifier); ok {
					names[id.Name.String()] = true
				}
			})
		}
		e.parameterScopes = append(e.parameterScopes, parameterScope{int(node.Idx0()), int(node.Idx1()), names})
	})
}

// collectScopedURLDefaults follows URL-shaped defaults in object destructuring
// without promoting the literal by itself. The alias is usable only inside its
// containing function; request evidence must still come from a request sink.
func (e *extractor) collectScopedURLDefaults(root ast.Node) {
	type sourceRange struct{ start, end int }
	var functions []sourceRange
	e.walkStatic(root, func(n any) {
		switch fn := n.(type) {
		case *ast.FunctionLiteral:
			functions = append(functions, sourceRange{int(fn.Idx0()), int(fn.Idx1())})
		case *ast.ArrowFunctionLiteral:
			functions = append(functions, sourceRange{int(fn.Idx0()), int(fn.Idx1())})
		}
	})

	owner := func(index int) (sourceRange, bool) {
		var best sourceRange
		found := false
		for _, scope := range functions {
			if scope.start <= index && index < scope.end && (!found || scope.end-scope.start < best.end-best.start) {
				best, found = scope, true
			}
		}
		return best, found
	}
	add := func(index int, key, name string, value ast.Expression) {
		if name == "" || !requestURLField(key) {
			return
		}
		raw, certain := e.eval(value)
		if !certain || !endpointShaped(raw) || jsext.IsSourceModulePath(raw) {
			return
		}
		scope, ok := owner(index)
		if !ok {
			return
		}
		e.scopedURLDefaults = append(e.scopedURLDefaults, scopedURLDefault{
			start: scope.start, end: scope.end, index: index, name: name, value: raw,
		})
	}
	var collectPattern func(ast.BindingTarget, int)
	collectPattern = func(target ast.BindingTarget, index int) {
		pattern, ok := target.(*ast.ObjectPattern)
		if !ok {
			return
		}
		for _, property := range pattern.Properties {
			switch property := property.(type) {
			case *ast.PropertyKeyed:
				key := keyName(property.Key)
				switch value := property.Value.(type) {
				case *ast.AssignExpression:
					if id, ok := value.Left.(*ast.Identifier); ok {
						add(index, key, id.Name.String(), value.Right)
					}
				case ast.BindingTarget:
					collectPattern(value, index)
				}
			case *ast.PropertyShort:
				if property.Initializer != nil {
					add(index, property.Name.Name.String(), property.Name.Name.String(), property.Initializer)
				}
			}
		}
	}
	e.walkStatic(root, func(n any) {
		var bindings []*ast.Binding
		switch declaration := n.(type) {
		case *ast.VariableStatement:
			bindings = declaration.List
		case *ast.LexicalDeclaration:
			bindings = declaration.List
		}
		for _, binding := range bindings {
			collectPattern(binding.Target, int(binding.Idx0()))
		}
	})
}

func requestURLField(name string) bool {
	lower := strings.ToLower(name)
	return jsext.IsURLishName(lower) || strings.Contains(lower, "apiurl") || strings.Contains(lower, "apiuri") || strings.Contains(lower, "endpoint")
}

func (e *extractor) scopedURLDefault(name string, index int) (*scopedURLDefault, bool) {
	var best *scopedURLDefault
	for i := range e.scopedURLDefaults {
		candidate := &e.scopedURLDefaults[i]
		if candidate.name != name || candidate.index > index || index < candidate.start || index >= candidate.end {
			continue
		}
		if best == nil || candidate.end-candidate.start < best.end-best.start ||
			(candidate.end-candidate.start == best.end-best.start && candidate.index > best.index) {
			best = candidate
		}
	}
	if best == nil {
		return nil, false
	}
	return best, true
}

func (e *extractor) nearestParameterScope(name string, index int) (*parameterScope, bool) {
	var best *parameterScope
	for i := range e.parameterScopes {
		candidate := &e.parameterScopes[i]
		if !candidate.names[name] || index < candidate.start || index >= candidate.end {
			continue
		}
		if best == nil || candidate.end-candidate.start < best.end-best.start {
			best = candidate
		}
	}
	return best, best != nil
}

// collectConsts 收集 `var X = "字面量"`，供常量传播使用。
// collectPrefixVars 记录被用作拼接前缀的变量。
//
// 判据是「出现在 + 的任一操作数位置，或出现在模板字符串的插值里」。
// 这样 `var API="/api/v3"; fetch(API+"/users")` 中的 API 不会被当成端点，
// 而 `var ep="/api/hidden/endpoint"`（从未参与拼接）会作为完整地址被收集。
func (e *extractor) collectPrefixVars(root ast.Node) {
	e.walkStatic(root, func(n any) {
		switch v := n.(type) {
		case *ast.BinaryExpression:
			if v.Operator != token.PLUS {
				return
			}
			markIdent(e.prefixVars, v.Left)
			markIdent(e.prefixVars, v.Right)
		case *ast.TemplateLiteral:
			for _, ex := range v.Expressions {
				markIdent(e.prefixVars, ex)
			}
		}
	})
}

// endpointShaped 判断一个「裸变量赋值」是否更像完整端点而不是可拼接的前缀。
//
// 变量赋值是最模糊的一类载体：`var base="/api/v3"` 是前缀，
// `var ep="/api/hidden/endpoint"` 是端点，两者都是「以 / 开头的字符串」。
// 除了「是否参与 + 拼接」之外，再叠一层形状判断：
//   - 绝对地址、带 query/fragment → 端点
//   - 路径段数 >= 3              → 端点（/api/v3 这类前缀通常只有 1~2 段）
//   - 末段含扩展名（.js/.json…）  → 端点
func endpointShaped(s string) bool {
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		return true
	}
	if strings.ContainsAny(s, "?#") {
		return true
	}
	if strings.HasSuffix(s, "/") {
		return false
	}
	trimmed := strings.Trim(s, "/")
	if segs := strings.Count(trimmed, "/") + 1; segs >= 3 {
		return true
	}
	last := trimmed
	if i := strings.LastIndex(trimmed, "/"); i >= 0 {
		last = trimmed[i+1:]
	}
	return strings.Contains(last, ".") || (strings.Count(trimmed, "/") >= 1 && !versionSegment.MatchString(last))
}

var versionSegment = regexp.MustCompile(`^v\d+(\.\d+)*$`)

// markIdent 把表达式里的标识符记进集合。
func markIdent(set map[string]bool, x ast.Expression) {
	if id, ok := x.(*ast.Identifier); ok {
		set[id.Name.String()] = true
	}
}

// collectCalls 从调用点提取 URL、方法、参数。这一类结果置信度更高，先入队。
func (e *extractor) collectCalls(root ast.Node) {
	e.walkStatic(root, func(n any) {
		ce, ok := n.(*ast.CallExpression)
		if !ok {
			return
		}
		if references := e.documentWriteScripts(ce); len(e.documentWriteRefs)+len(references) <= 128 {
			e.documentWriteRefs = append(e.documentWriteRefs, references...)
		}
		if req, ok := e.fromCall(ce); ok {
			for _, r := range e.conditionalRanges {
				if r.start <= int(ce.Idx0()) && int(ce.Idx0()) < r.end {
					req.Conditional = true
					break
				}
			}
			req.Conditional = req.Conditional || e.conditionalFunction(int(ce.Idx0()))
			e.out = append(e.out, req)
		} else {
			e.out = append(e.out, e.computedNavigation(ce)...)
		}
	})
}

func (e *extractor) callEvidence(obj, name string, args []ast.Expression) string {
	lower := strings.ToLower(name)
	if jsext.IsCommonRequestFunction(lower) {
		switch lower {
		case "ajax", "getjson", "request":
			if obj != "" && !e.isHTTPClient(obj) {
				if lower == "request" && len(args) > 0 {
					if raw, _ := e.eval(args[0]); urlLike(jsext.TrimCallURL(raw)) {
						return jsext.EvidenceCall
					}
				}
				return ""
			}
		}
		return jsext.EvidenceCall
	}
	if _, verb := httpVerbs[lower]; verb {
		if obj != "" && e.isHTTPClient(obj) {
			return jsext.EvidenceCall
		}
		if len(args) > 0 {
			// Unknown receivers may be Map, Headers or FormData. Bare keys
			// do not prove a request; known HTTP clients above retain them.
			if raw, _ := e.eval(args[0]); urlLike(jsext.TrimCallURL(raw)) && (endpointShaped(raw) || strings.HasPrefix(raw, "/")) {
				return jsext.EvidenceCall
			}
		}
	}
	if obj == "" && e.isHTTPClient(name) {
		return jsext.EvidenceCall
	}
	if obj != "" && e.isHTTPClient(obj) && len(args) > 0 {
		if raw, _ := e.eval(args[0]); urlLike(jsext.TrimCallURL(raw)) {
			// A module name is insufficient to prove arbitrary exports send requests.
			return jsext.EvidenceCallCandidate
		}
	}
	if jsext.IsNavigationCall(obj, name) {
		return jsext.EvidenceNavigation
	}
	if lower == "open" && len(args) >= 2 {
		if method, certain := e.eval(args[0]); certain && jsext.IsHTTPVerb(method) {
			return jsext.EvidenceCall
		}
	}
	if jsext.IsNavigationCall(obj, name) {
		return jsext.EvidenceNavigation
	}
	return ""
}

func (e *extractor) fromCall(ce *ast.CallExpression) (jsext.Request, bool) {
	obj, name := calleeOf(ce.Callee)
	// Symbol registry keys are identifiers, even when they contain dots/slashes.
	// Keep the same literal when it appears in fetch/URL contexts elsewhere.
	if jsext.IsSymbolKeyCall(obj, name) {
		return jsext.Request{}, false
	}
	args := ce.ArgumentList
	if module, known := e.modules[strings.Split(obj, ".")[0]]; known {
		if _, verb := httpVerbs[strings.ToLower(name)]; !httpModule(module.path) || verb && e.lexicalBindingAt(strings.Split(obj, ".")[0], int(ce.Idx0())) != module.binding {
			if len(args) > 0 {
				if raw, _ := e.eval(args[0]); urlLike(raw) {
					return jsext.Request{URL: raw, Confidence: "clue", Evidence: jsext.EvidenceCallCandidate}, true
				}
			}
			return jsext.Request{}, false
		}
	}
	if len(args) == 0 || name == "" {
		return jsext.Request{}, false
	}
	if name == "fetch" && (obj == "" || obj == "window" || obj == "globalThis" || obj == "self") {
		if e.urlObjectInput(args[0]) {
			return e.staticURLInput(ce)
		}
	}
	if name == "fetch" && (obj == "" || obj == "window" || obj == "globalThis" || obj == "self") && len(args) == 1 {
		if input := e.staticRequestInput(ce); input != nil {
			copy := *ce
			copy.ArgumentList = input.ArgumentList
			return e.fromCall(&copy)
		}
	}
	if name == "import" || name == "__import" {
		if raw, certain := e.eval(args[0]); urlLike(raw) {
			conf := jsext.Certain
			if !certain {
				conf = jsext.Template
			}
			return jsext.Request{URL: raw, Confidence: conf, Evidence: jsext.EvidenceModule}, true
		}
		return jsext.Request{}, false
	}
	evidence := e.callEvidence(obj, name, args)
	if evidence == "" {
		if method, ok := e.fetcherCallbackMethod(ce.ArgumentList); ok {
			raw, certain := e.eval(args[0])
			if urlLike(raw) {
				conf := jsext.Certain
				if !certain {
					conf = jsext.Template
				}
				return jsext.Request{URL: raw, Method: method, Confidence: conf, Evidence: jsext.EvidenceCall}, true
			}
		}
		return jsext.Request{}, false
	}

	// $.ajax({url:"...", type:"POST", data:{...}}) —— URL 与参数都在配置对象里
	if len(args) == 1 {
		if u := e.objField(args[0], "url"); u != nil {
			raw, certain := e.eval(u)
			raw = jsext.TrimCallURL(raw)
			if urlLike(raw) {
				method := ""
				for _, f := range []string{"method", "type"} {
					if v := e.objField(args[0], f); v != nil {
						if sv, ok := v.(*ast.StringLiteral); ok {
							method = strings.ToUpper(sv.Value.String())
							if method == "" {
								continue
							}
							break
						}
					}
				}
				if method == "" && strings.EqualFold(name, "ajax") {
					method = "GET"
				}
				dataParams := e.objKeys(e.objField(args[0], "data"))
				var queryParams, bodyParams []string
				if strings.EqualFold(method, "GET") {
					queryParams = dataParams
				} else {
					bodyParams = dataParams
				}
				conf := jsext.Certain
				if !certain {
					conf = jsext.Template
				}
				return e.jqueryRequest(jsext.Request{
					URL: raw, Method: method,
					QueryParams: queryParams, BodyParams: bodyParams,
					Headers:    e.headersForCall(ce),
					Confidence: conf,
					Evidence:   evidence,
				}, ce, nil), true
			}
		}
	}

	// 动态 import("./chunk.js")：预处理后可能被改成 __import(...)
	// xhr.open("PUT", url) 的 URL 在第二个位置，第一个是方法
	urlIdx := 0
	method := ""
	if evidence == jsext.EvidenceCall && strings.EqualFold(name, "open") && len(args) >= 2 {
		urlIdx = 1
		if m, certain := e.eval(args[0]); certain {
			method = strings.ToUpper(strings.TrimSpace(m))
		}
	}

	raw, certain := e.eval(args[urlIdx])
	raw = jsext.TrimCallURL(raw)
	requestRelative := evidence == jsext.EvidenceCall && strings.Contains(raw, "/") &&
		!strings.HasPrefix(raw, "/") && !strings.Contains(raw, ":") && urlLike("./"+raw)
	if !urlLike(raw) && !requestRelative && !(evidence == jsext.EvidenceNavigation && jsext.NavigationPath(raw)) {
		return jsext.Request{}, false
	}
	if jsext.IsSystemFilesystemCall(name, raw) {
		return jsext.Request{}, false
	}
	if jsext.IsTranslationKeyCall(name, raw) {
		return jsext.Request{}, false
	}
	if _, verbCall := httpVerbs[strings.ToLower(name)]; verbCall && !strings.ContainsAny(raw, "/?#") && strings.Contains(raw, ".") {
		return jsext.Request{}, false
	}
	if baseURL := e.clientBases[obj]; baseURL != "" {
		raw = jsext.JoinBaseURL(baseURL, raw)
	}

	if fetchLike(name) && len(args) > 1 && !e.fetchOptionsSafe(args[1]) {
		return jsext.Request{URL: raw, Confidence: "clue", Evidence: evidence}, true
	}
	if e.damaged[name] || e.damaged[strings.Split(obj, ".")[0]] {
		return jsext.Request{URL: raw, Confidence: "clue", Evidence: evidence}, true
	}
	if method == "" {
		method = e.methodOf(obj, name, args)
	}
	if method == "" && evidence == jsext.EvidenceNavigation {
		method = "GET"
	}
	return e.resolvedCallRequest(ce, raw, certain, method, evidence), true
}

// The caller proves URL provenance; extraction of the request contract is shared.
func (e *extractor) resolvedCallRequest(ce *ast.CallExpression, raw string, certain bool, method, evidence string) jsext.Request {
	obj, name := calleeOf(ce.Callee)
	args := ce.ArgumentList
	query, body := e.paramsOf(obj, name, args)

	conf := jsext.Certain
	if !certain {
		conf = jsext.Template
	}
	if e.unknownBases[obj] {
		conf = "clue"
	}
	if evidence == jsext.EvidenceCallCandidate {
		conf = "clue"
	}
	return e.jqueryRequest(jsext.Request{
		URL:               raw,
		Method:            method,
		QueryParams:       query,
		BodyParams:        body,
		JSONBodyParams:    e.jsonParamsOf(obj, name, args),
		StaticRequestBody: e.staticJSONBody(ce, method, evidence),
		Headers:           e.headersForCall(ce),
		Confidence:        conf,
		Evidence:          evidence,
	}, ce, nil)
}

func (e *extractor) headersForCall(call *ast.CallExpression) map[string]string {
	obj, name := calleeOf(call.Callee)
	lower := strings.ToLower(name)
	if lower == "open" {
		return cloneHeaders(e.xhrHeaders[int(call.Idx0())])
	}
	args := call.ArgumentList
	if len(args) == 0 {
		return nil
	}
	switch lower {
	case "fetch", "$fetch", "ofetch", "usefetch":
		if len(args) > 1 {
			return e.headersFromOptions(args[1])
		}
	case "ajax":
		if obj == "$" || obj == "jQuery" {
			return e.headersFromOptions(args[0])
		}
	case "request":
		if e.isHTTPClient(obj) {
			return e.headersFromOptions(args[0])
		}
	}
	if obj == "" && e.isHTTPClient(name) {
		return e.headersFromOptions(args[0])
	}
	if e.isHTTPClient(obj) && obj != "$" && obj != "jQuery" {
		optionIndex := 1
		switch lower {
		case "post", "put", "patch":
			optionIndex = 2
		case "get", "delete", "head", "options":
			optionIndex = 1
		default:
			return nil
		}
		if optionIndex < len(args) {
			return e.headersFromOptions(args[optionIndex])
		}
	}
	return nil
}

func (e *extractor) headersFromOptions(options ast.Expression) map[string]string {
	return e.staticHeaders(e.objField(options, "headers"))
}

func (e *extractor) staticHeaders(value ast.Expression) map[string]string {
	if value == nil {
		return nil
	}
	if constructor, ok := value.(*ast.NewExpression); ok {
		obj, name := calleeOf(constructor.Callee)
		if obj == "" && name == "Headers" && len(constructor.ArgumentList) > 0 {
			value = constructor.ArgumentList[0]
		}
	}
	value = e.objectLiteral(value)
	object, ok := value.(*ast.ObjectLiteral)
	if !ok {
		return nil
	}
	var headers map[string]string
	for _, property := range object.Value {
		keyed, ok := property.(*ast.PropertyKeyed)
		if !ok {
			continue
		}
		name := keyName(keyed.Key)
		headerValue, certain := e.eval(keyed.Value)
		if !certain {
			continue
		}
		headers = jsext.SetStaticHeader(headers, name, headerValue)
	}
	return headers
}

func (e *extractor) collectXHRHeaders(root ast.Node) map[int]map[string]string {
	type sourceRange struct{ start, end int }
	type callInfo struct {
		call       *ast.CallExpression
		object     string
		name       string
		start      int
		scopeStart int
		scopeEnd   int
	}
	var scopes []sourceRange
	var calls []callInfo
	e.walkStatic(root, func(node any) {
		switch value := node.(type) {
		case *ast.FunctionLiteral:
			scopes = append(scopes, sourceRange{int(value.Idx0()), int(value.Idx1())})
		case *ast.ArrowFunctionLiteral:
			scopes = append(scopes, sourceRange{int(value.Idx0()), int(value.Idx1())})
		case *ast.CallExpression:
			object, name := calleeOf(value.Callee)
			if name == "" {
				return
			}
			index := int(value.Idx0())
			info := callInfo{call: value, object: object, name: strings.ToLower(name), start: index, scopeStart: -1}
			bestSpan := int(^uint(0) >> 1)
			for _, scope := range scopes {
				if scope.start <= index && index < scope.end && scope.end-scope.start < bestSpan {
					info.scopeStart, info.scopeEnd = scope.start, scope.end
					bestSpan = scope.end - scope.start
				}
			}
			calls = append(calls, info)
		}
	})
	sort.Slice(calls, func(i, j int) bool { return calls[i].start < calls[j].start })
	result := make(map[int]map[string]string)
	for i, open := range calls {
		if open.name != "open" || open.object == "" {
			continue
		}
		end := int(^uint(0) >> 1)
		for j := i + 1; j < len(calls); j++ {
			candidate := calls[j]
			if candidate.object != open.object || candidate.scopeStart != open.scopeStart || candidate.scopeEnd != open.scopeEnd {
				continue
			}
			if candidate.name == "open" || candidate.name == "send" {
				end = candidate.start
				break
			}
		}
		var headers map[string]string
		for j := i + 1; j < len(calls) && calls[j].start < end; j++ {
			candidate := calls[j]
			if candidate.object != open.object || candidate.scopeStart != open.scopeStart || candidate.scopeEnd != open.scopeEnd || candidate.name != "setrequestheader" {
				continue
			}
			args := candidate.call.ArgumentList
			if len(args) < 2 {
				continue
			}
			name, nameCertain := e.eval(args[0])
			value, valueCertain := e.eval(args[1])
			if nameCertain && valueCertain {
				headers = jsext.AppendStaticHeader(headers, name, value)
			}
		}
		if len(headers) > 0 {
			result[open.start] = headers
		}
	}
	return result
}

func cloneHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	cloned := make(map[string]string, len(headers))
	for name, value := range headers {
		cloned[name] = value
	}
	return cloned
}

// fetcherCallbackMethod recognizes data-fetch hooks such as useSWR(key,
// fetcher). The callback must pass its first parameter directly to a known
// request sink, so unrelated URL-like arguments remain clues.
func (e *extractor) fetcherCallbackMethod(args []ast.Expression) (string, bool) {
	if len(args) < 2 {
		return "", false
	}
	var params *ast.ParameterList
	var body any
	var callback ast.Node
	switch fn := args[1].(type) {
	case *ast.FunctionLiteral:
		params, body, callback = fn.ParameterList, fn.Body, fn
	case *ast.ArrowFunctionLiteral:
		params, body, callback = fn.ParameterList, fn.Body, fn
	default:
		return "", false
	}
	if params == nil || len(params.List) == 0 {
		return "", false
	}
	param, ok := params.List[0].Target.(*ast.Identifier)
	if !ok {
		return "", false
	}
	callbackName := param.Name.String()
	method := e.requestSinkMethod(body, callbackName, callback)
	if method != "" {
		return method, true
	}
	callbackStart, callbackEnd := int(callback.Idx0()), int(callback.Idx1())
	walk(body, func(n any) {
		call, ok := n.(*ast.CallExpression)
		if !ok {
			return
		}
		var nested ast.Node
		var nestedParams *ast.ParameterList
		var nestedBody any
		switch fn := call.Callee.(type) {
		case *ast.FunctionLiteral:
			nested, nestedParams, nestedBody = fn, fn.ParameterList, fn.Body
		case *ast.ArrowFunctionLiteral:
			nested, nestedParams, nestedBody = fn, fn.ParameterList, fn.Body
		default:
			return
		}
		if nestedParams == nil {
			return
		}
		for i, arg := range call.ArgumentList {
			if i >= len(nestedParams.List) {
				break
			}
			argID, ok := arg.(*ast.Identifier)
			if !ok || argID.Name.String() != callbackName {
				continue
			}
			argScope, ok := e.nearestParameterScope(callbackName, int(argID.Idx0()))
			if !ok || argScope.start != callbackStart || argScope.end != callbackEnd {
				continue
			}
			nestedParam, ok := nestedParams.List[i].Target.(*ast.Identifier)
			if !ok {
				continue
			}
			if method = e.requestSinkMethod(nestedBody, nestedParam.Name.String(), nested); method != "" {
				return
			}
		}
	})
	if method != "" {
		return method, true
	}
	return "", false
}

func (e *extractor) requestSinkMethod(body any, paramName string, owner ast.Node) string {
	ownerStart, ownerEnd := int(owner.Idx0()), int(owner.Idx1())
	var method string
	walk(body, func(n any) {
		call, ok := n.(*ast.CallExpression)
		if !ok {
			return
		}
		obj, name := calleeOf(call.Callee)
		urlIndex := 0
		if strings.EqualFold(name, "open") {
			urlIndex = 1
		}
		if len(call.ArgumentList) <= urlIndex {
			return
		}
		urlArg, ok := call.ArgumentList[urlIndex].(*ast.Identifier)
		if !ok || urlArg.Name.String() != paramName || e.callEvidence(obj, name, call.ArgumentList) != jsext.EvidenceCall {
			return
		}
		scope, ok := e.nearestParameterScope(paramName, int(urlArg.Idx0()))
		if !ok || scope.start != ownerStart || scope.end != ownerEnd {
			return
		}
		method = e.methodOf(obj, name, call.ArgumentList)
		if strings.EqualFold(name, "open") && len(call.ArgumentList) > 0 {
			if value, certain := e.eval(call.ArgumentList[0]); certain && jsext.IsHTTPVerb(value) {
				method = strings.ToUpper(value)
			}
		}
		if method == "" {
			method = "GET"
		}
	})
	return method
}

// collectBinaries 处理不在调用参数中的字符串拼接（例如赋值给 location、变量初始化）。
func (e *extractor) collectBinaries(root ast.Node) {
	type cand struct {
		text       string
		start, end int
		certain    bool
	}
	var cands []cand

	e.walkStatic(root, func(n any) {
		be, ok := n.(*ast.BinaryExpression)
		if !ok || be.Operator != token.PLUS {
			return
		}
		s, certain := e.eval(be)
		if !urlLike(s) {
			return
		}
		cands = append(cands, cand{s, int(be.Idx0()), int(be.Idx1()), certain})
	})

	for i, a := range cands {
		// 丢掉被其它候选严格包含的子表达式（a+b+c 里会同时产出 a+b 和 a+b+c）
		inner := false
		for j, b := range cands {
			if i == j {
				continue
			}
			if b.start <= a.start && a.end <= b.end && (b.start < a.start || a.end < b.end) {
				inner = true
				break
			}
		}
		if inner {
			continue
		}
		conf := jsext.Certain
		if !a.certain {
			conf = jsext.Template
		}
		e.out = append(e.out, jsext.Request{URL: a.text, Confidence: conf, Evidence: jsext.EvidenceExpression})
	}
}

// collectLiterals 收集「不是调用参数、也不是拼接」的独立字符串字面量。
//
// 之前的实现只看调用参数和 + 拼接，导致三类常见写法整体丢失：
//   - a.href = "/dyn/page"        赋值给成员的字符串
//   - {plain: "/api/in-js-file"}  对象属性值
//   - ["/api/a", "/api/b"]        数组元素
//
// 只认「完全可确定」的字面量，且赋值只认成员赋值（a.x = ...），
// 不认 `var base = "/api"` 这类通常作为前缀的常量，避免把 base 当成接口。
func (e *extractor) collectLiterals(root ast.Node) {
	emit := func(x ast.Expression, evidence string) {
		if x == nil {
			return
		}
		if e.jqueryInputs[int(x.Idx0())] {
			return
		}
		v, certain := e.eval(x)
		if !certain || !standaloneURL(v) {
			return
		}
		e.out = append(e.out, jsext.Request{URL: v, Confidence: jsext.Certain, Evidence: evidence})
	}
	// emitBare 处理 var/let/const 直接赋一个完整地址（而非前缀）的情况：
	// `var api = "/api/hidden/endpoint"` 只在正则时代能拿到，
	// AST 独占结果后就会漏。用 prefixVars 排除前缀型常量。
	emitBare := func(list []*ast.Binding) {
		for _, b := range list {
			id, ok := b.Target.(*ast.Identifier)
			if !ok || b.Initializer == nil {
				continue
			}
			if e.prefixVars[id.Name.String()] {
				continue
			}
			if v, certain := e.eval(b.Initializer); !certain || !endpointShaped(v) {
				continue
			}
			emit(b.Initializer, jsext.EvidenceDataLiteral)
		}
	}
	e.walkStatic(root, func(n any) {
		switch v := n.(type) {
		case *ast.AssignExpression:
			if jsext.IsNavigationAssignmentPath(expressionPath(v.Left)) {
				value, certain := e.eval(v.Right)
				if urlLike(value) {
					confidence := jsext.Certain
					if !certain {
						confidence = jsext.Template
					}
					e.out = append(e.out, jsext.Request{
						URL: value, Method: "GET", Confidence: confidence, Evidence: jsext.EvidenceNavigation,
					})
				}
				return
			}
			// 只认「赋值给 URL 语义的成员」：a.href / f.src / cfg.url。
			// 不加这层会把打包器的 o.p = "/static/js/"（publicPath）
			// 当成一个地址，凭空多出一条 /static/js/ 的 404。
			if !urlishMember(v.Left) {
				return
			}
			emit(v.Right, jsext.EvidenceLiteral)
		case *ast.ObjectLiteral:
			for _, prop := range v.Value {
				if kv, ok := prop.(*ast.PropertyKeyed); ok {
					value, certain := e.eval(kv.Value)
					if keyName(kv.Key) == "path" && certain && standaloneURL(value) && e.stringLoaderConfiguration(v) {
						e.out = append(e.out, jsext.Request{URL: value, Confidence: "clue", Evidence: jsext.EvidenceConfiguration})
						continue
					}
					if !jsext.IsURLishName(keyName(kv.Key)) &&
						(!certain || !endpointShaped(value) || jsext.IsSourceModulePath(value)) {
						continue
					}
					emit(kv.Value, jsext.EvidenceLiteral)
				}
			}
		case *ast.ArrayLiteral:
			for _, el := range v.Value {
				emit(el, jsext.EvidenceDataLiteral)
			}
		case *ast.VariableStatement:
			emitBare(v.List)
		case *ast.LexicalDeclaration:
			emitBare(v.List)
		}
	})
}

// standaloneURL 是 collectLiterals 专用判定，比 urlLike 更严：
// 必须能从站点根或绝对地址锚定。
//
// 放宽到 urlLike 会把路由配置里的相对子路由（path:"user/:id"）当成地址，
// 解析后变成 /static/js/user/:id 这种不存在的路径。
func standaloneURL(s string) bool {
	if jsext.IsSystemFilesystemPath(s) {
		return false
	}
	if !urlLike(s) {
		return false
	}
	for _, p := range []string{"/", "http://", "https://", "./", "../"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// urlishMember 判断赋值左侧是否具有 URL 语义。
func urlishMember(left ast.Expression) bool {
	var name string
	switch v := left.(type) {
	case *ast.DotExpression:
		name = v.Identifier.Name.String()
	case *ast.BracketExpression:
		if sl, ok := v.Member.(*ast.StringLiteral); ok {
			name = sl.Value.String()
		}
	default:
		return false
	}
	switch strings.ToLower(name) {
	case "href", "src", "action", "url", "uri", "path", "pathname",
		"location", "redirect", "endpoint", "link", "target", "data":
		return true
	}
	return false
}

func expressionPath(expression ast.Expression) string {
	switch value := expression.(type) {
	case *ast.Identifier:
		return value.Name.String()
	case *ast.DotExpression:
		left := expressionPath(value.Left)
		if left == "" {
			return ""
		}
		return left + "." + value.Identifier.Name.String()
	default:
		return ""
	}
}

// methodOf 从调用点推断 HTTP 方法。
func (e *extractor) methodOf(obj, name string, args []ast.Expression) string {
	lower := strings.ToLower(name)

	// 已知 HTTP 客户端对象上的动词方法：axios.post、$.get、http.delete ...
	if e.isHTTPClient(obj) {
		if lower == "getjson" && (obj == "$" || obj == "jQuery") {
			return "GET"
		}
		if m, ok := httpVerbs[lower]; ok {
			return m
		}
	}

	// 压缩后的调用点：webpack/terser 会把 axios 压成 n，对象名不再可信。
	// 此时退化为「属性名是 HTTP 动词 + 首参确实像地址」才判定，
	// 避免把 store.get("token") 这类普通读取误判成请求。
	if m, ok := httpVerbs[lower]; ok && len(args) > 0 {
		if raw, _ := e.eval(args[0]); urlLike(jsext.TrimCallURL(raw)) {
			return m
		}
	}

	switch lower {
	case "fetch", "$fetch", "ofetch", "usefetch":
		if len(args) >= 2 {
			if v := e.objField(args[1], "method"); v != nil {
				if s, ok := v.(*ast.StringLiteral); ok {
					return strings.ToUpper(s.Value.String())
				}
			}
		}
		return "GET" // fetch 默认 GET
	case "sendbeacon":
		return "POST"
	case "ajax":
		if len(args) >= 1 {
			if v := e.objField(args[0], "type"); v != nil {
				if s, ok := v.(*ast.StringLiteral); ok {
					return strings.ToUpper(s.Value.String())
				}
			}
			if v := e.objField(args[0], "method"); v != nil {
				if s, ok := v.(*ast.StringLiteral); ok {
					return strings.ToUpper(s.Value.String())
				}
			}
		}
		return "GET"
	}
	return ""
}

// paramsOf 从调用参数中提取 query / body 参数名。
func (e *extractor) jsonParamsOf(obj, name string, args []ast.Expression) []string {
	if len(args) < 2 {
		return nil
	}
	lower := strings.ToLower(name)
	if e.isHTTPClient(obj) && obj != "$" && obj != "jQuery" && (lower == "post" || lower == "put" || lower == "patch") {
		return e.objKeys(args[1])
	}
	if lower == "fetch" || lower == "$fetch" || lower == "ofetch" || lower == "usefetch" {
		b := e.objField(args[1], "body")
		if lower != "fetch" {
			if keys := e.objKeys(b); len(keys) > 0 {
				return keys
			}
		}
		if call, ok := b.(*ast.CallExpression); ok {
			o, n := calleeOf(call.Callee)
			if o == "JSON" && n == "stringify" && len(call.ArgumentList) > 0 {
				return e.objKeys(call.ArgumentList[0])
			}
		}
	}
	return nil
}

func (e *extractor) paramsOf(obj, name string, args []ast.Expression) (query, body []string) {
	if len(args) < 2 {
		return nil, nil
	}
	second := args[1]
	lower := strings.ToLower(name)

	if e.isHTTPClient(obj) {
		switch lower {
		case "get", "getjson", "delete", "head", "options":
			// axios.get(url, {params:{a,b}}) / $.get(url, {a,b})
			if p := e.objField(second, "params"); p != nil {
				query = e.objKeys(p)
			} else if obj == "$" || obj == "jQuery" {
				query = e.objKeys(second)
			}
		case "post", "put", "patch":
			// axios.post(url, {a,b})
			body = e.objKeys(second)
		}
		return query, body
	}

	if lower == "fetch" || lower == "$fetch" || lower == "ofetch" || lower == "usefetch" {
		if b := e.objField(second, "body"); b != nil {
			body = e.objKeys(b)
			if len(body) == 0 {
				method := e.methodOf(obj, name, args)
				if method != "" && method != "GET" && method != "HEAD" {
					body = e.searchParamsBodyKeys(b)
				}
			}
		}
	}
	return query, body
}

// objKeys 取对象字面量的键名。
func (e *extractor) objKeys(x ast.Expression) []string {
	x = e.objectLiteral(x)
	ol, ok := x.(*ast.ObjectLiteral)
	if !ok {
		return nil
	}
	var keys []string
	for _, p := range ol.Value {
		switch v := p.(type) {
		case *ast.PropertyKeyed:
			if k := keyName(v.Key); k != "" {
				keys = jsext.AddParam(keys, k)
			}
		case *ast.PropertyShort:
			keys = jsext.AddParam(keys, v.Name.Name.String())
		}
	}
	return keys
}

// objField 取对象字面量中指定字段的值。
func (e *extractor) objField(x ast.Expression, field string) ast.Expression {
	x = e.objectLiteral(x)
	ol, ok := x.(*ast.ObjectLiteral)
	if !ok {
		return nil
	}
	for _, p := range ol.Value {
		switch property := p.(type) {
		case *ast.PropertyKeyed:
			if keyName(property.Key) == field {
				return property.Value
			}
		case *ast.PropertyShort:
			if property.Name.Name.String() == field {
				return &property.Name
			}
		}
	}
	return nil
}

// objectLiteral resolves only an unmodified, in-scope local binding. Keeping
// this proof narrow lets request options and body objects be declared once and
// reused without guessing values for function parameters or reassigned vars.
func (e *extractor) objectLiteral(x ast.Expression) ast.Expression {
	seen := map[*lexicalBinding]bool{}
	for depth := 0; depth < 32; depth++ {
		id, ok := x.(*ast.Identifier)
		if !ok {
			return x
		}
		binding := e.lexicalBindingAt(id.Name.String(), int(id.Idx0()))
		if binding == nil || binding.invalid || binding.init == nil || binding.index > int(id.Idx0()) || seen[binding] {
			return nil
		}
		seen[binding] = true
		x = binding.init
	}
	return nil
}

// eval 做部分求值：字面量与已知常量拼接，未知节点记为 EXPR。
func (e *extractor) eval(n ast.Expression) (string, bool) {
	switch v := n.(type) {
	case *ast.DotExpression:
		return e.importedConstant(v)
	case *ast.StringLiteral:
		return v.Value.String(), true
	case *ast.Identifier:
		index := int(v.Idx0())
		parameter, hasParameter := e.nearestParameterScope(v.Name.String(), index)
		binding, hasBinding := e.scopedURLDefault(v.Name.String(), index)
		if hasBinding && (!hasParameter || binding.end-binding.start < parameter.end-parameter.start) {
			return binding.value, true
		}
		if hasParameter {
			return "EXPR", false
		}
		if hasBinding {
			return binding.value, true
		}
		return e.lexicalString(v.Name.String(), index)
	case *ast.BinaryExpression:
		if v.Operator == token.PLUS {
			l, lok := e.eval(v.Left)
			r, rok := e.eval(v.Right)
			return l + r, lok && rok
		}
	case *ast.TemplateLiteral:
		// ``${base}/orders/${id}``：Vue 3 / Vite / 现代 axios 里极常见。
		// Elements 比 Expressions 多一个（首尾各一个纯文本段），逐段拼。
		var sb strings.Builder
		certain := true
		for i, el := range v.Elements {
			if el != nil {
				sb.WriteString(el.Literal)
			}
			if i < len(v.Expressions) {
				v2, ok := e.eval(v.Expressions[i])
				if !ok {
					certain = false
				}
				sb.WriteString(v2)
			}
		}
		return sb.String(), certain
	case *ast.CallExpression:
		return e.constantCall(v)
	case *ast.NewExpression:
		target, known := e.requestURLConstructor(v)
		if known && target.kind != base.KindUnresolvedOrigin {
			return target.url.String(), target.certain
		}

	}
	return "EXPR", false
}

// calleeOf 拆出调用接收者与方法名：axios.post -> ("axios","post")，fetch -> ("","fetch")。
func calleeOf(callee ast.Expression) (obj, name string) {
	switch c := callee.(type) {
	case *ast.Identifier:
		return "", c.Name.String()
	case *ast.DotExpression:
		return expressionPath(c.Left), c.Identifier.Name.String()
	case *ast.SequenceExpression:
		if len(c.Sequence) > 0 {
			return calleeOf(c.Sequence[len(c.Sequence)-1])
		}
	}
	return "", ""
}

func keyName(x ast.Expression) string {
	switch k := x.(type) {
	case *ast.Identifier:
		return k.Name.String()
	case *ast.StringLiteral:
		return k.Value.String()
	}
	return ""
}

func (e *extractor) collectComments(src []byte) {
	for _, comment := range jsext.SourceMapComments(src) {
		if raw := comment.URL; jsext.IsUsableSourceMapReference(raw) && urlLike(raw) {
			e.out = append(e.out, jsext.Request{URL: raw, Confidence: jsext.Certain, Evidence: jsext.EvidenceComment})
		}
	}
}

// urlLike 判断字符串是否像一个可采集的地址，过滤掉文案、类名等噪音。
// mimeRe 匹配 MIME 类型（text/plain、application/json）。
var mimeRe = regexp.MustCompile(`^[a-z][a-z0-9.+-]*/[a-z][a-z0-9.+-]*$`)

// linkRelWords 是 link 的 rel 取值，常作为字符串常量出现在 JS 里。
var linkRelWords = map[string]bool{
	"preload": true, "modulepreload": true, "prefetch": true, "preconnect": true,
	"dns-prefetch": true, "stylesheet": true, "canonical": true, "alternate": true,
	"icon": true, "manifest": true, "noopener": true, "noreferrer": true,
}

// nonURLLiteral 判断字面量是否属于「像路径但其实不是地址」的常见形态。
//
// 实测在 Vite 站点的 JS 里，`"text/plain"`、`"modulepreload"`、`"Running..."`
// 都会被当成候选，解析成 /assets/text/plain 这类必然 404 的地址。
func nonURLLiteral(s string) bool {
	if mimeRe.MatchString(s) {
		return true
	}
	if linkRelWords[strings.ToLower(s)] {
		return true
	}
	if strings.Contains(s, "...") { // 省略号，UI 文案
		return true
	}
	if strings.ContainsAny(s, "*") { // 通配（含正则片段 /* ）
		return true
	}
	return false
}

func urlLike(s string) bool {
	if s == "" || len(s) > 2048 || nonURLLiteral(s) {
		return false
	}
	if strings.ContainsAny(s, " \t\n\r") {
		return false
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "//") {
		return true
	}
	if strings.HasPrefix(s, "/") {
		// A single directory-like segment is usually a base path or a browser
		// token (for example "Edge/"); API routes and module paths have more shape.
		if strings.HasSuffix(s, "/") && strings.Count(strings.Trim(s, "/"), "/") == 0 {
			return false
		}
		return len(s) > 1
	}
	if strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") {
		return len(s) > 1
	}
	// 无前导斜杠时要求含 "/" 或形如 a.b 的扩展名。
	// 以 "." 开头的字符串一律不认：那是 CSS 选择器（`.blocks`）、
	// 相对模块（已在上面的分支处理）或省略号，都不是地址。
	if strings.HasPrefix(s, ".") {
		return false
	}
	if strings.HasSuffix(s, "/") && strings.Count(strings.Trim(s, "/"), "/") == 0 {
		return false
	}
	return strings.Contains(s, "/") || strings.Contains(s, ".")
}

// walk 反射遍历 AST（goja 未导出 Walker）。
func walk(n any, fn func(any)) {
	if n == nil {
		return
	}
	v := reflect.ValueOf(n)
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return
		}
		fn(n)
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return
	}
	for i := 0; i < v.NumField(); i++ {
		walkField(v.Field(i), fn)
	}
}

func walkField(f reflect.Value, fn func(any)) {
	switch f.Kind() {
	case reflect.Ptr, reflect.Interface:
		if f.CanInterface() && !f.IsNil() {
			walk(f.Interface(), fn)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < f.Len(); i++ {
			walkField(f.Index(i), fn)
		}
	}
}
