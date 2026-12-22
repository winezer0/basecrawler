// Package treesitter 用 odvcencio/gotreesitter（纯 Go 的 tree-sitter 运行时）
// 实现 jsext 引擎。
//
// 与 goja 版的差别在于数据来源：goja 提供 Go 结构体形式的 AST，可以直接类型断言；
// tree-sitter 提供按语法规则命名的节点树，需要按节点类型名（call_expression /
// member_expression / pair ...）匹配，并用 ChildByFieldName 取具名子节点。
//
// 语法覆盖更完整（支持 ESM 的 import/export 与动态 import），代价是解析速度
// 明显慢于 goja（实测 47KB 约 100ms，goja 约 1.3ms）。
package treesitter

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/odvcencio/gotreesitter"
	jsgrammar "github.com/odvcencio/gotreesitter/grammars/javascript"
	"github.com/winezer0/basecrawler/internal/jsext"
)

// sourceMapRe 匹配 //# sourceMappingURL=app.js.map 这类注释。
var sourceMapRe = regexp.MustCompile(`[#@]\s*sourceMappingURL=(\S+)`)

var httpVerbs = map[string]string{
	"get": "GET", "post": "POST", "put": "PUT",
	"delete": "DELETE", "patch": "PATCH", "head": "HEAD", "options": "OPTIONS",
}

var httpClients = map[string]bool{
	"axios": true, "$": true, "jQuery": true,
	"http": true, "request": true, "client": true, "api": true, "req": true,
}

// Extract 解析 JS 源码并返回请求候选。
func Extract(src []byte) ([]jsext.Request, error) {
	return ExtractWithConstraints(src, nil)
}

// ExtractWithConstraints keeps declarations available for scope resolution,
// then omits extraction from source regions proven unreachable by the peer AST.
func ExtractWithConstraints(src []byte, deadRanges []jsext.ByteRange) ([]jsext.Request, error) {
	lang := jsgrammar.Language()
	p := gotreesitter.NewParser(lang)
	tree, err := p.Parse(src)
	if err != nil {
		return nil, err
	}
	defer tree.Release()

	e := &extractor{
		src: src, lang: lang,
		scopes:         newScopeTable(),
		prefixVars:     map[string]bool{},
		imports:        map[string]importRef{},
		httpClients:    map[string]bool{},
		clientBases:    map[string]string{},
		unknownBases:   map[string]bool{},
		objectBindings: map[objectBindingKey][]*objectBinding{},
	}
	root := tree.RootNode()
	// 绑定先建：方法判定发生在收集调用点的当时，映射晚建等于没有。
	e.collectImportBindings(root)
	e.collectConsts(root)
	e.deadRanges = deadRanges
	e.collectObjectBindings(root)
	e.collectConditionalBranches(root)
	e.collectHTTPClients(root)
	e.xhrHeaders = e.collectXHRHeaders(root)
	e.collectCalls(root)
	e.collectDatasetRequests(root)
	e.collectBinaries(root)
	e.collectPrefixVars(root)
	e.collectLiterals(root)
	e.collectComments(root)
	e.collectImports(root)
	return jsext.Dedup(e.out), nil
}

// collectDatasetRequests resolves endpoints assembled from framework-rendered
// data attributes, for example fetch(`/${node.dataset.apiRoot}/${node.dataset.apiName}`).
// The attributes are emitted as object properties by JSX/Vue compilers, so this
// works without a DOM or browser and only promotes them when the source also
// contains a request sink using both dataset fields.
func (e *extractor) collectDatasetRequests(root *gotreesitter.Node) {
	source := string(e.src)
	if !strings.Contains(source, ".dataset.apiRoot") || !strings.Contains(source, ".dataset.apiName") {
		return
	}
	seen := map[string]bool{}
	appendEndpoint := func(apiRoot, apiName string) {
		if apiRoot == "" || apiName == "" {
			return
		}
		endpoint := "/" + strings.Trim(apiRoot, "/") + "/" + strings.Trim(apiName, "/")
		if !urlLike(endpoint) || seen[endpoint] {
			return
		}
		seen[endpoint] = true
		e.out = append(e.out, jsext.Request{
			URL: endpoint, Method: "GET", Confidence: jsext.Certain, Evidence: jsext.EvidenceCall,
		})
	}
	e.walk(root, func(n *gotreesitter.Node) {
		if n.Type(e.lang) != "object" {
			return
		}
		rootField := e.objField(n, "data-api-root")
		nameField := e.objField(n, "data-api-name")
		apiRoot, rootOK := e.eval(rootField)
		apiName, nameOK := e.eval(nameField)
		if !rootOK || !nameOK || apiRoot == "" || apiName == "" {
			return
		}
		appendEndpoint(apiRoot, apiName)
	})
	// Some compilers serialize the same DOM contract as flattened attribute
	// arrays (Angular) or HTML strings (Svelte). Read only adjacent key/value
	// pairs and keep the same source-level dataset-use gate above.
	quote := `[\x27\x22\x60]`
	arrayPair := regexp.MustCompile(quote + `data-api-root` + quote + `\s*,\s*` + quote + `([^\x27\x22\x60]*)` + quote + `\s*,\s*` + quote + `data-api-name` + quote + `\s*,\s*` + quote + `([^\x27\x22\x60]*)` + quote)
	for _, match := range arrayPair.FindAllStringSubmatch(source, -1) {
		appendEndpoint(match[1], match[2])
	}
	for _, attrOrder := range [][2]string{{"data-api-root", "data-api-name"}, {"data-api-name", "data-api-root"}} {
		pair := regexp.MustCompile(regexp.QuoteMeta(attrOrder[0]) + `=` + quote + `([^\x27\x22\x60<>]+)` + quote + `[^>]{0,512}` + regexp.QuoteMeta(attrOrder[1]) + `=` + quote + `([^\x27\x22\x60<>]+)` + quote)
		for _, match := range pair.FindAllStringSubmatch(source, -1) {
			if attrOrder[0] == "data-api-root" {
				appendEndpoint(match[1], match[2])
			} else {
				appendEndpoint(match[2], match[1])
			}
		}
	}
}

type extractor struct {
	conditionalRanges []jsext.ByteRange
	deadRanges        []jsext.ByteRange
	src               []byte
	lang              *gotreesitter.Language
	// scopes 是按作用域分层的常量表，见 scopes.go。
	scopes *scopeTable
	// curScope 是当前遍历位置所在的作用域，由 walk 维护。
	curScope uint32
	// prefixVars 记录被当作拼接前缀使用的变量，用于区分 base 常量与完整端点。
	prefixVars   map[string]bool
	httpClients  map[string]bool
	clientBases  map[string]string
	unknownBases map[string]bool
	xhrHeaders   map[uint32]map[string]string
	// imports 把 import 绑定还原成「本地名 → 来源」，供方法判定使用。
	imports        map[string]importRef
	objectBindings map[objectBindingKey][]*objectBinding
	out            []jsext.Request
}

// collectPrefixVars 记录被用作拼接前缀的变量（与 goja 引擎同一判据）。
func (e *extractor) collectPrefixVars(root *gotreesitter.Node) {
	mark := func(n *gotreesitter.Node) {
		if n != nil && n.Type(e.lang) == "identifier" {
			e.prefixVars[n.Text(e.src)] = true
		}
	}
	e.walk(root, func(n *gotreesitter.Node) {
		switch n.Type(e.lang) {
		case "binary_expression":
			isPlus := false
			for i := 0; i < n.ChildCount(); i++ {
				if n.Child(i).Type(e.lang) == "+" {
					isPlus = true
					break
				}
			}
			if !isPlus {
				return
			}
			for _, c := range namedChildren(n) {
				mark(c)
			}
		case "template_substitution":
			for _, c := range namedChildren(n) {
				mark(c)
			}
		}
	})
}

// collectConsts 收集 `var X = "字面量"` 与 `const X = "字面量"`。
func (e *extractor) collectConsts(root *gotreesitter.Node) {
	e.walk(root, func(n *gotreesitter.Node) {
		if n.Type(e.lang) != "variable_declarator" {
			return
		}
		name := n.ChildByFieldName("name", e.lang)
		value := n.ChildByFieldName("value", e.lang)
		if name == nil || value == nil || name.Type(e.lang) != "identifier" {
			return
		}
		// 用部分求值而非只认字面量：`var u = c + "/orders"` 同样可静态确定。
		// 值记在声明处所在的作用域，避免跨模块同名变量互相覆盖。
		if v, certain := e.eval(value); certain && v != "" {
			e.scopes.set(e.curScope, name.Text(e.src), v)
		}
	})
}

func (e *extractor) collectHTTPClients(root *gotreesitter.Node) {
	e.walk(root, func(n *gotreesitter.Node) {
		if n.Type(e.lang) != "variable_declarator" {
			return
		}
		name := n.ChildByFieldName("name", e.lang)
		value := n.ChildByFieldName("value", e.lang)
		if name == nil || value == nil || name.Type(e.lang) != "identifier" || value.Type(e.lang) != "call_expression" {
			return
		}
		fn := value.ChildByFieldName("function", e.lang)
		obj, method := e.calleeOf(fn)
		if !strings.EqualFold(method, "create") || !(strings.EqualFold(obj, "axios") || obj == "http" || obj == "request") {
			return
		}
		client := name.Text(e.src)
		e.httpClients[client] = true
		args := namedChildren(value.ChildByFieldName("arguments", e.lang))
		if len(args) == 0 {
			return
		}
		baseExpr := e.objField(args[0], "baseURL")
		if baseExpr == nil {
			return
		}
		if raw, certain := e.eval(baseExpr); certain && raw != "" {
			e.clientBases[client] = raw
		} else {
			e.unknownBases[client] = true
		}
	})
}

func (e *extractor) isHTTPClient(obj string) bool {
	return httpClients[obj] || e.httpClients[obj]
}

// collectImports 提取静态 import 语句的模块路径（`import x from "./dep.mjs"`）。
func (e *extractor) collectImports(root *gotreesitter.Node) {
	e.walk(root, func(n *gotreesitter.Node) {
		// export {x} from "./a.js" 同样携带模块路径，必须一起收：
		// 这类再导出在代码分割产物里很常见，漏掉就少一批 chunk。
		if t := n.Type(e.lang); t != "import_statement" && t != "export_statement" {
			return
		}
		src := n.ChildByFieldName("source", e.lang)
		if src == nil {
			return
		}
		if v, ok := e.literal(src); ok && urlLike(v) {
			e.out = append(e.out, jsext.Request{URL: v, Method: "GET", Kind: "chunk", Confidence: jsext.Certain})
		}
	})
}

// collectComments 提取注释里的 sourceMappingURL——它能顺藤摸到前端源码结构。
func (e *extractor) collectComments(root *gotreesitter.Node) {
	e.walk(root, func(n *gotreesitter.Node) {
		if n.Type(e.lang) != "comment" {
			return
		}
		m := sourceMapRe.FindStringSubmatch(n.Text(e.src))
		if len(m) < 2 {
			return
		}
		if jsext.IsUsableSourceMapReference(m[1]) && urlLike(m[1]) {
			e.out = append(e.out, jsext.Request{URL: m[1], Confidence: jsext.Certain})
		}
	})
}

func (e *extractor) collectCalls(root *gotreesitter.Node) {
	e.walk(root, func(n *gotreesitter.Node) {
		if n.Type(e.lang) != "call_expression" {
			return
		}
		if req, ok := e.fromCall(n); ok {
			req.Conditional = e.conditionalCall(n)
			e.out = append(e.out, req)
		}
	})
}

func (e *extractor) callEvidence(obj, name string, args []*gotreesitter.Node) string {
	lower := strings.ToLower(name)
	if e.importedMethod(name) != "" {
		return jsext.EvidenceCall
	}
	if _, imported := e.imports[name]; imported && len(args) > 0 {
		if raw, _ := e.eval(args[0]); urlLike(raw) {
			return jsext.EvidenceCallCandidate
		}
	}
	if jsext.IsCommonRequestFunction(lower) {
		switch lower {
		case "ajax", "getjson", "request":
			if obj != "" && !e.isHTTPClient(obj) {
				if lower == "request" && len(args) > 0 {
					if raw, _ := e.eval(args[0]); urlLike(raw) {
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
			if raw, _ := e.eval(args[0]); urlLike(raw) {
				return jsext.EvidenceCall
			}
		}
	}
	if obj == "" && e.isHTTPClient(name) {
		return jsext.EvidenceCall
	}
	if obj != "" && e.isHTTPClient(obj) && len(args) > 0 {
		if raw, _ := e.eval(args[0]); urlLike(raw) {
			return jsext.EvidenceCall
		}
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

func (e *extractor) fromCall(n *gotreesitter.Node) (jsext.Request, bool) {
	fnNode := n.ChildByFieldName("function", e.lang)
	argsNode := n.ChildByFieldName("arguments", e.lang)
	if fnNode == nil || argsNode == nil {
		return jsext.Request{}, false
	}

	obj, name := e.calleeOf(fnNode)
	if name == "" {
		return jsext.Request{}, false
	}
	if jsext.IsSymbolKeyCall(obj, name) {
		return jsext.Request{}, false
	}
	// 动态 import("./chunk.js")：callee 是关键字 import，参数就是要加载的模块
	if name == "import" && len(namedChildren(argsNode)) >= 1 {
		arg := namedChildren(argsNode)[0]
		if raw, certain := e.eval(arg); urlLike(raw) {
			conf := jsext.Certain
			if !certain {
				conf = jsext.Template
			}
			return jsext.Request{URL: raw, Method: "GET", Kind: "chunk", Confidence: conf, Evidence: jsext.EvidenceModule}, true
		}
		return jsext.Request{}, false
	}
	args := namedChildren(argsNode)
	evidence := e.callEvidence(obj, name, args)
	if evidence == "" {
		return jsext.Request{}, false
	}

	// $.ajax({url:"...", type:"POST", data:{...}}) —— URL 与参数都在配置对象里
	if len(args) == 1 {
		if u := e.objField(args[0], "url"); u != nil {
			raw, certain := e.eval(u)
			if urlLike(raw) {
				method := ""
				for _, f := range []string{"type", "method"} {
					if v := e.objField(args[0], f); v != nil {
						if sv, ok := e.literal(v); ok {
							method = strings.ToUpper(sv)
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
				return jsext.Request{
					URL: raw, Method: method,
					QueryParams: queryParams, BodyParams: bodyParams,
					Headers:    e.headersForCall(n),
					Confidence: conf,
					Evidence:   evidence,
				}, true
			}
		}
	}

	// xhr.open("PUT", url)：URL 在第二个位置
	urlIdx := 0
	method := ""
	if strings.EqualFold(name, "open") && len(args) >= 2 {
		urlIdx = 1
		if m, ok := e.literal(args[0]); ok {
			method = strings.ToUpper(strings.TrimSpace(m))
		}
	}
	if urlIdx >= len(args) {
		return jsext.Request{}, false
	}

	raw, certain := e.eval(args[urlIdx])
	if !urlLike(raw) {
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
	if method == "" {
		method = e.methodOf(obj, name, args)
	}
	if method == "" && evidence == jsext.EvidenceNavigation {
		method = "GET"
	}
	query, body := e.paramsOf(obj, name, args)
	for _, parameter := range jsext.URLQueryParams(raw) {
		query = jsext.AddParam(query, parameter)
	}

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
	if strings.EqualFold(name, "fetch") && len(args) > 1 && !e.fetchOptionsSafe(args[1]) {
		conf = "clue"
	}
	return jsext.Request{
		URL: raw, Method: method,
		QueryParams: query, BodyParams: body,
		JSONBodyParams: e.jsonParamsOf(obj, name, args),
		Headers:        e.headersForCall(n),
		Confidence:     conf,
		Evidence:       evidence,
	}, true
}

func (e *extractor) headersForCall(call *gotreesitter.Node) map[string]string {
	function := call.ChildByFieldName("function", e.lang)
	argsNode := call.ChildByFieldName("arguments", e.lang)
	obj, name := e.calleeOf(function)
	lower := strings.ToLower(name)
	if lower == "open" {
		return cloneHeaders(e.xhrHeaders[call.StartByte()])
	}
	args := namedChildren(argsNode)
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

func (e *extractor) headersFromOptions(options *gotreesitter.Node) map[string]string {
	return e.staticHeaders(e.objField(options, "headers"))
}

func (e *extractor) staticHeaders(value *gotreesitter.Node) map[string]string {
	if value == nil {
		return nil
	}
	if object, ok := e.resolveObjectLiteral(value); ok {
		value = object
	}
	if value.Type(e.lang) == "new_expression" {
		constructor := value.ChildByFieldName("constructor", e.lang)
		obj, name := e.calleeOf(constructor)
		if obj == "" && name == "Headers" {
			args := namedChildren(value.ChildByFieldName("arguments", e.lang))
			if len(args) > 0 {
				value = args[0]
			}
		}
	}
	if value.Type(e.lang) != "object" {
		return nil
	}
	var headers map[string]string
	for _, property := range namedChildren(value) {
		switch property.Type(e.lang) {
		case "pair":
			key := property.ChildByFieldName("key", e.lang)
			value := property.ChildByFieldName("value", e.lang)
			if key == nil || value == nil || key.Type(e.lang) == "computed_property_name" {
				continue
			}
			name := strings.Trim(key.Text(e.src), `"'`)
			headerValue, certain := e.eval(value)
			if certain {
				headers = jsext.SetStaticHeader(headers, name, headerValue)
			}
		case "shorthand_property_identifier":
			name := property.Text(e.src)
			headerValue, certain := e.eval(property)
			if certain {
				headers = jsext.SetStaticHeader(headers, name, headerValue)
			}
		}
	}
	return headers
}

func (e *extractor) collectXHRHeaders(root *gotreesitter.Node) map[uint32]map[string]string {
	type callInfo struct {
		node   *gotreesitter.Node
		object string
		name   string
		start  uint32
		scope  uint32
	}
	var calls []callInfo
	e.walk(root, func(node *gotreesitter.Node) {
		if node.Type(e.lang) != "call_expression" {
			return
		}
		object, name := e.calleeOf(node.ChildByFieldName("function", e.lang))
		if name != "" {
			calls = append(calls, callInfo{node: node, object: object, name: strings.ToLower(name), start: node.StartByte(), scope: e.curScope})
		}
	})
	sort.Slice(calls, func(i, j int) bool { return calls[i].start < calls[j].start })
	result := make(map[uint32]map[string]string)
	for i, open := range calls {
		if open.name != "open" || open.object == "" {
			continue
		}
		end := ^uint32(0)
		for j := i + 1; j < len(calls); j++ {
			candidate := calls[j]
			if candidate.object != open.object || candidate.scope != open.scope {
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
			if candidate.object != open.object || candidate.scope != open.scope || candidate.name != "setrequestheader" {
				continue
			}
			args := namedChildren(candidate.node.ChildByFieldName("arguments", e.lang))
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

// collectBinaries 处理调用参数之外的字符串拼接。
func (e *extractor) collectBinaries(root *gotreesitter.Node) {
	type cand struct {
		text       string
		start, end uint32
		certain    bool
	}
	var cands []cand

	e.walk(root, func(n *gotreesitter.Node) {
		if n.Type(e.lang) != "binary_expression" {
			return
		}
		op := n.ChildByFieldName("operator", e.lang)
		if op == nil || op.Text(e.src) != "+" {
			return
		}
		s, certain := e.eval(n)
		if !urlLike(s) {
			return
		}
		cands = append(cands, cand{s, n.StartByte(), n.EndByte(), certain})
	})

	for i, a := range cands {
		inner := false
		for j, b := range cands {
			if i != j && b.start <= a.start && a.end <= b.end && (b.start < a.start || a.end < b.end) {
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

func (e *extractor) methodOf(obj, name string, args []*gotreesitter.Node) string {
	// import 别名：`import { get as fetchIt }` 之后 fetchIt("/x") 也判 GET。
	// 只对裸标识符生效——obj.method 形式另有判定路径。
	if obj == "" {
		if m := e.importedMethod(name); m != "" {
			return m
		}
	}
	lower := strings.ToLower(name)
	if e.isHTTPClient(obj) {
		if m, ok := httpVerbs[lower]; ok {
			return m
		}
	}

	// 压缩后对象名不可信（axios -> n）：属性名是动词且首参像地址时才判定，
	// 避免把 store.get("token") 这类普通读取误判成请求。
	if m, ok := httpVerbs[lower]; ok && len(args) > 0 {
		if raw, _ := e.eval(args[0]); urlLike(raw) {
			return m
		}
	}
	switch lower {
	case "fetch":
		if len(args) >= 2 {
			options, known := e.resolveObjectLiteral(args[1])
			if !known {
				return ""
			}
			if v := e.objField(options, "method"); v != nil {
				if s, ok := e.literal(v); ok {
					if isKnownHTTPVerb(s) {
						return strings.ToUpper(s)
					}
					return ""
				}
				return ""
			}
		}
		return "GET"
	case "sendbeacon":
		return "POST"
	case "ajax":
		if len(args) >= 1 {
			for _, f := range []string{"type", "method"} {
				if v := e.objField(args[0], f); v != nil {
					if s, ok := e.literal(v); ok {
						return strings.ToUpper(s)
					}
				}
			}
		}
		return "GET"
	}
	return ""
}

func (e *extractor) jsonParamsOf(obj, name string, args []*gotreesitter.Node) []string {
	if len(args) < 2 {
		return nil
	}
	lower := strings.ToLower(name)
	if e.isHTTPClient(obj) && obj != "$" && obj != "jQuery" && (lower == "post" || lower == "put" || lower == "patch") {
		return e.objKeys(args[1])
	}
	if lower == "fetch" {
		b := e.objField(args[1], "body")
		if b != nil && b.Type(e.lang) == "call_expression" {
			o, n := e.calleeOf(b.ChildByFieldName("function", e.lang))
			if o == "JSON" && n == "stringify" {
				a := namedChildren(b.ChildByFieldName("arguments", e.lang))
				if len(a) > 0 {
					return e.objKeys(a[0])
				}
			}
		}
	}
	return nil
}

func (e *extractor) paramsOf(obj, name string, args []*gotreesitter.Node) (query, body []string) {
	if len(args) < 2 {
		return nil, nil
	}
	second := args[1]
	lower := strings.ToLower(name)

	if e.isHTTPClient(obj) {
		switch lower {
		case "get", "delete", "head", "options":
			if p := e.objField(second, "params"); p != nil {
				query = e.objKeys(p)
			} else if obj == "$" || obj == "jQuery" {
				query = e.objKeys(second)
			}
		case "post", "put", "patch":
			body = e.objKeys(second)
		}
		return query, body
	}
	if lower == "fetch" {
		if b := e.objField(second, "body"); b != nil {
			body = e.objKeys(b)
		}
	}
	return query, body
}

func (e *extractor) objKeys(n *gotreesitter.Node) []string {
	if object, ok := e.resolveObjectLiteral(n); ok {
		n = object
	}
	if n == nil || n.Type(e.lang) != "object" {
		return nil
	}
	var keys []string
	for i := 0; i < n.NamedChildCount(); i++ {
		p := n.NamedChild(i)
		switch p.Type(e.lang) {
		case "pair":

			if k := p.ChildByFieldName("key", e.lang); k != nil {
				keys = jsext.AddParam(keys, strings.Trim(k.Text(e.src), `"'`))
			}
		case "shorthand_property_identifier":
			keys = jsext.AddParam(keys, p.Text(e.src))
		}
	}
	return keys
}

func (e *extractor) objField(n *gotreesitter.Node, field string) *gotreesitter.Node {
	if object, ok := e.resolveObjectLiteral(n); ok {
		n = object
	}
	if n == nil || n.Type(e.lang) != "object" {
		return nil
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		p := n.NamedChild(i)
		if p.Type(e.lang) == "shorthand_property_identifier" && p.Text(e.src) == field {
			return p
		}
		if p.Type(e.lang) != "pair" {
			continue
		}
		k := p.ChildByFieldName("key", e.lang)
		if k != nil && strings.Trim(k.Text(e.src), `"'`) == field {
			return p.ChildByFieldName("value", e.lang)
		}
	}
	return nil
}

// eval 做部分求值。
func (e *extractor) eval(n *gotreesitter.Node) (string, bool) {
	if n == nil {
		return "EXPR", false
	}
	switch n.Type(e.lang) {
	case "string", "template_string":
		return e.literal(n)
	case "identifier":
		if s, ok := e.scopes.lookup(n.Text(e.src), e.curScope); ok {
			return s, true
		}
	case "binary_expression":
		op := n.ChildByFieldName("operator", e.lang)
		if op != nil && op.Text(e.src) == "+" {
			l, lok := e.eval(n.ChildByFieldName("left", e.lang))
			r, rok := e.eval(n.ChildByFieldName("right", e.lang))
			return l + r, lok && rok
		}
	case "parenthesized_expression":
		if c := namedChildren(n); len(c) == 1 {
			return e.eval(c[0])
		}
	case "new_expression":
		constructor := n.ChildByFieldName("constructor", e.lang)
		obj, name := e.calleeOf(constructor)
		if !jsext.IsURLConstructor(obj, name) {
			return "EXPR", false
		}
		args := namedChildren(n.ChildByFieldName("arguments", e.lang))
		if len(args) == 0 {
			return "EXPR", false
		}
		input, inputCertain := e.eval(args[0])
		base, baseCertain := "", false
		if len(args) > 1 {
			base, baseCertain = e.eval(args[1])
		}
		return jsext.ResolveURLConstructor(input, inputCertain, base, baseCertain)
	case "call_expression":
		fn := n.ChildByFieldName("function", e.lang)
		args := namedChildren(n.ChildByFieldName("arguments", e.lang))
		if fn != nil && fn.Type(e.lang) == "member_expression" {
			object := fn.ChildByFieldName("object", e.lang)
			property := fn.ChildByFieldName("property", e.lang)
			if property != nil && property.Text(e.src) == "fromCharCode" && object != nil && object.Text(e.src) == "String" {
				var decoded strings.Builder
				for _, arg := range args {
					value, err := strconv.ParseInt(arg.Text(e.src), 0, 32)
					if err != nil {
						return "EXPR", false
					}
					decoded.WriteRune(rune(value))
				}
				return decoded.String(), len(args) > 0
			}
			if property != nil && property.Text(e.src) == "join" && object != nil && object.Type(e.lang) == "array" {
				parts := namedChildren(object)
				values := make([]string, 0, len(parts))
				for _, part := range parts {
					value, ok := e.eval(part)
					if !ok {
						return "EXPR", false
					}
					values = append(values, value)
				}
				separator := ","
				if len(args) > 0 {
					if value, ok := e.eval(args[0]); ok {
						separator = value
					} else {
						return "EXPR", false
					}
				}
				return strings.Join(values, separator), true
			}
		}
	}
	return "EXPR", false
}

// literal 取字符串或模板字符串的字面值，含插值则判为不确定。
func (e *extractor) literal(n *gotreesitter.Node) (string, bool) {
	if n == nil {
		return "", false
	}
	switch n.Type(e.lang) {
	case "string":
		for i := 0; i < n.ChildCount(); i++ {
			if c := n.Child(i); c.Type(e.lang) == "string_fragment" {
				return c.Text(e.src), true
			}
		}
		return "", false
	case "template_string":
		// 无插值时直接返回字面量；有插值时逐段拼接，
		// 能求值的插值代入，未知的记 EXPR —— 与 `+` 拼接的处理保持一致。
		var sb strings.Builder
		certain := true
		for i := 0; i < n.ChildCount(); i++ {
			c := n.Child(i)
			switch c.Type(e.lang) {
			case "string_fragment":
				sb.WriteString(c.Text(e.src))
			case "template_substitution":
				var inner *gotreesitter.Node
				for _, ch := range namedChildren(c) {
					inner = ch
					break
				}
				v, ok := e.eval(inner)
				if !ok {
					certain = false
				}
				sb.WriteString(v)
			}
		}
		return sb.String(), certain
	}
	return "", false
}

// collectLiterals 收集独立字符串字面量（成员赋值 / 对象属性值 / 数组元素），
// 与 goja 引擎保持同一套覆盖范围。
func (e *extractor) collectLiterals(root *gotreesitter.Node) {
	emit := func(n *gotreesitter.Node, evidence string) {
		if n == nil {
			return
		}
		v, certain := e.eval(n)
		if !certain || !standaloneURL(v) {
			return
		}
		e.out = append(e.out, jsext.Request{URL: v, Confidence: jsext.Certain, Evidence: evidence})
	}
	e.walk(root, func(n *gotreesitter.Node) {
		switch n.Type(e.lang) {
		case "assignment_expression":
			left := n.ChildByFieldName("left", e.lang)
			if left == nil {
				return
			}
			if jsext.IsNavigationAssignmentPath(e.memberPath(left)) {
				value, certain := e.eval(n.ChildByFieldName("right", e.lang))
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
			switch left.Type(e.lang) {
			case "member_expression", "subscript_expression":
				if !urlishMemberNode(left, e.src, e.lang) {
					return
				}
				emit(n.ChildByFieldName("right", e.lang), jsext.EvidenceLiteral)
			}
		case "pair":
			if key := n.ChildByFieldName("key", e.lang); key != nil && strings.Trim(key.Text(e.src), `"'`) == "path" {
				object := n.Parent()
				if object != nil && object.Type(e.lang) == "object" && e.stringLoaderConfiguration(object) {
					if value, ok := e.eval(n.ChildByFieldName("value", e.lang)); ok && standaloneURL(value) {
						e.out = append(e.out, jsext.Request{URL: value, Confidence: "clue", Evidence: jsext.EvidenceConfiguration})
					}
					return
				}
			}
			// 对象属性值是最模糊的一类载体：`{url:"/api/orders"}` 是端点，
			// `{STATIC:"/static/"}` 与 `{VUE_APP_API:"/api/v3"}` 是可拼接前缀。
			if e.pairValueUsable(n) {
				emit(n.ChildByFieldName("value", e.lang), jsext.EvidenceLiteral)
			}
		case "array":
			for _, c := range namedChildren(n) {
				emit(c, jsext.EvidenceDataLiteral)
			}
		case "variable_declarator":
			// 裸变量赋值：排除前缀型常量，且要求形状像端点（见 endpointShaped）。
			name := n.ChildByFieldName("name", e.lang)
			value := n.ChildByFieldName("value", e.lang)
			if name == nil || value == nil || name.Type(e.lang) != "identifier" {
				return
			}
			if e.prefixVars[name.Text(e.src)] {
				return
			}
			if v, certain := e.eval(value); !certain || !endpointShaped(v) {
				return
			}
			emit(value, jsext.EvidenceDataLiteral)
		}
	})
}

// pairValueUsable 判断对象属性值是否值得作为地址候选。
//
// 两层判定：
//  1. 键名本身有地址语义（url/path/endpoint/api...）→ 直接收，
//     这类契约明确，`{url:"/api"}` 即使是前缀也是调用方要的；
//  2. 键名无语义 → 要求值具备端点形状，把 `{STATIC:"/static/"}` 这类
//     配置前缀挡掉，否则每个配置块会贡献 1~3 条必然 404 的地址。
func (e *extractor) pairValueUsable(n *gotreesitter.Node) bool {
	val := n.ChildByFieldName("value", e.lang)
	if val == nil {
		return false
	}
	if key := n.ChildByFieldName("key", e.lang); key != nil {
		if jsext.IsURLishName(strings.Trim(key.Text(e.src), `"'`)) {
			return true
		}
	}
	s, certain := e.eval(val)
	return certain && endpointShaped(s) && !jsext.IsSourceModulePath(s)
}

// urlishNames 是「键名/属性名具备地址语义」的取值集合。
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
	// 以 / 结尾的是目录或前缀（`/static/`），拼上任何片段才是地址
	if strings.HasSuffix(s, "/") {
		return false
	}
	trimmed := strings.Trim(s, "/")
	if trimmed == "" {
		return false
	}
	segs := strings.Split(trimmed, "/")
	if len(segs) >= 3 {
		return true
	}
	last := segs[len(segs)-1]
	if strings.Contains(last, ".") {
		return true
	}
	// 版本号段几乎总是前缀：`/api/v3` + `/orders`
	if versionSegRe.MatchString(last) {
		return false
	}
	// 两段以上、末段不是版本号，按端点收；单段太模糊（`/static`、`/home`），
	// 猜它必然制造 404。
	return len(segs) >= 2
}

// versionSegRe 匹配版本号形态的路径段。
var versionSegRe = regexp.MustCompile(`^v\d+(\.\d+)*$`)

// standaloneURL 与 goja 引擎保持同一判定：必须能锚定到站点根或绝对地址。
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

// urlishMemberNode 判断成员赋值的属性名是否具备 URL 语义。
func urlishMemberNode(left *gotreesitter.Node, src []byte, lang *gotreesitter.Language) bool {
	var name string
	switch left.Type(lang) {
	case "member_expression":
		if p := left.ChildByFieldName("property", lang); p != nil {
			name = p.Text(src)
		}
	case "subscript_expression":
		if c := namedChildren(left); len(c) >= 2 {
			name = strings.Trim(c[1].Text(src), `"'`+"`")
		}
	default:
		return false
	}
	return jsext.IsURLishName(name)
}

func (e *extractor) calleeOf(n *gotreesitter.Node) (obj, name string) {
	switch n.Type(e.lang) {
	case "identifier", "import", "import_statement":
		return "", n.Text(e.src)
	case "member_expression":
		objNode := n.ChildByFieldName("object", e.lang)
		propNode := n.ChildByFieldName("property", e.lang)
		if propNode == nil {
			return "", ""
		}
		if objNode != nil && objNode.Type(e.lang) == "identifier" {
			obj = objNode.Text(e.src)
		}
		return obj, propNode.Text(e.src)
	}
	return "", ""
}

func (e *extractor) memberPath(n *gotreesitter.Node) string {
	if n == nil {
		return ""
	}
	switch n.Type(e.lang) {
	case "identifier":
		return n.Text(e.src)
	case "member_expression":
		object := e.memberPath(n.ChildByFieldName("object", e.lang))
		property := n.ChildByFieldName("property", e.lang)
		if object == "" || property == nil {
			return ""
		}
		return object + "." + property.Text(e.src)
	default:
		return ""
	}
}

// walk 深度优先遍历所有节点（含未命名节点），沿路维护作用域上下文。
//
// 回调不感知作用域：eval 从 e.curScope 读当前作用域，
// 进入/离开函数边界时自动切换，调用方无需关心。
func (e *extractor) walk(n *gotreesitter.Node, fn func(*gotreesitter.Node)) {
	if n == nil {
		return
	}
	start, end := int(n.StartByte()), int(n.EndByte())
	for _, region := range e.deadRanges {
		if region.Start <= start && end <= region.End {
			return
		}
	}
	prev := e.curScope
	if id, ok := e.enterScope(n); ok {
		e.curScope = id
	}
	fn(n)
	for i := 0; i < n.ChildCount(); i++ {
		e.walk(n.Child(i), fn)
	}
	e.curScope = prev
}

func namedChildren(n *gotreesitter.Node) []*gotreesitter.Node {
	if n == nil {
		return nil
	}
	out := make([]*gotreesitter.Node, 0, n.NamedChildCount())
	for i := 0; i < n.NamedChildCount(); i++ {
		out = append(out, n.NamedChild(i))
	}
	return out
}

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
		if strings.HasSuffix(s, "/") && strings.Count(strings.Trim(s, "/"), "/") == 0 {
			return false
		}
		return len(s) > 1
	}
	if strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") {
		return len(s) > 1
	}
	// Bare dotted tokens remain candidates in URL-taking calls for parity with Goja.
	// HTTP verb calls filter property-shaped tokens in fromCall.
	if strings.HasPrefix(s, ".") {
		return false
	}
	if strings.HasSuffix(s, "/") && strings.Count(strings.Trim(s, "/"), "/") == 0 {
		return false
	}
	return strings.Contains(s, "/") || strings.Contains(s, ".")
}
