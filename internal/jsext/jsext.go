// Package jsext defines static JavaScript request evidence and extraction contracts.
// Extraction never executes source; definite requests and template clues remain distinct.
package jsext

import (
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"unicode"
)

// Request 是从 JS 源码中识别出的一个请求候选。
// ByteRange identifies a statically proven unreachable source region.
type ByteRange struct{ Start, End int }

type Request struct {
	// URL 提取到的地址，可能是相对路径。
	URL string
	// Method 推断出的 HTTP 方法，空表示未知。
	Method string
	// Kind preserves explicit module-loading semantics through the adapter.
	Kind string
	// Evidence distinguishes request sinks from strings that merely look like URLs.
	Evidence string
	// Conditional means a surrounding execution branch has not been resolved.
	Conditional bool
	// QueryParams 从调用参数里推断出的 query 参数名（有序、去重）。
	QueryParams []string
	// BodyParams 从请求体对象里推断出的字段名。
	BodyParams []string
	// JSONBodyParams carries explicit JSON encoding evidence independently of generic body keys.
	JSONBodyParams []string
	// StaticRequestBody is a JSON contract, never evidence of execution.
	StaticRequestBody *string
	// Headers contains only request-scoped headers whose names and values were statically resolved.
	Headers map[string]string
	// Confidence 见 Certain / Template。
	Confidence string
}

// 置信度取值。
const (
	// Certain 表示 URL 由字面量与已知常量拼接而成，可直接访问。
	Certain = "certain"
	// Template 表示 URL 中含有无法静态求值的占位符（EXPR）。
	Template = "template"
	// EvidenceCall marks a URL argument passed to a recognized network request API.
	EvidenceCall = "request-call"
	// EvidenceModule marks a dynamic module or asset import.
	EvidenceModule = "module-load"
	// EvidenceExpression marks a URL reconstructed from a non-call expression.
	EvidenceExpression = "expression"
	// EvidenceLiteral marks a standalone path-shaped string without a request sink.
	EvidenceLiteral = "literal"
	// EvidenceDataLiteral is a bare constant or array item without a URL sink.
	EvidenceDataLiteral = "data-literal"
	// EvidenceConfiguration is a path in a non-callable loader configuration.
	EvidenceConfiguration = "configuration-path"
	// EvidenceComment marks a sourceMappingURL declaration.
	EvidenceComment = "comment-reference"
	// EvidenceNavigation marks a recognized client-side route navigation call.
	EvidenceNavigation = "navigation-call"
	// EvidenceCallCandidate marks an imported helper call that looks URL-shaped
	// but is not from a known HTTP client.
	EvidenceCallCandidate = "call-candidate"
)

// IsHTTPVerb reports whether method is a standard HTTP method used by request
// APIs or XMLHttpRequest.open.
func IsHTTPVerb(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS":
		return true
	default:
		return false
	}
}

// IsUsableSourceMapReference reports whether a sourceMappingURL value can be
// fetched as an external URL. Escaped line terminators and control characters
// are invalid in a URL token and commonly indicate that generated source text
// was consumed past the end of the annotation.
func IsUsableSourceMapReference(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 || strings.HasPrefix(strings.ToLower(raw), "data:") {
		return false
	}
	for _, r := range raw {
		if r == '\\' || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// IsCommonRequestFunction lists call names whose first argument is commonly a
// request URL. Parser engines still validate client receivers for ambiguous
// methods such as ajax, request, and getJSON.
func IsCommonRequestFunction(method string) bool {
	switch strings.ToLower(method) {
	case "fetch", "$fetch", "ofetch", "usefetch", "ajax", "getjson", "sendbeacon", "request":
		return true
	default:
		return false
	}
}

// IsNavigationCall recognizes common SPA and browser navigation sinks. It is
// deliberately receiver-aware so ordinary array/object push and replace calls
// are not treated as page URLs.
func IsNavigationCall(object, method string) bool {
	obj := strings.ToLower(object)
	switch strings.ToLower(method) {
	case "navigate", "redirect":
		return obj == "" || strings.Contains(obj, "router")
	case "push", "replace":
		return obj == "history" || strings.Contains(obj, "router") || strings.Contains(obj, "location")
	case "assign":
		return strings.Contains(obj, "location")
	case "open":
		return obj == "window" || obj == "globalthis"
	default:
		return false
	}
}

// IsURLishName reports whether an object key has explicit URL semantics.
func IsURLishName(name string) bool {
	switch strings.ToLower(name) {
	case "href", "src", "action", "url", "uri", "path", "pathname", "location", "redirect", "endpoint", "link", "target", "data":
		return true
	default:
		return false
	}
}

// IsSourceModulePath identifies source-file examples that commonly survive in
// framework bundles. JavaScript paths are classified only when they carry a
// source-tree marker; deployed chunk URLs without that marker remain eligible.
func IsSourceModulePath(raw string) bool {
	path := strings.ToLower(raw)
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	for _, ext := range []string{".vue", ".tsx", ".jsx", ".ts", ".mts", ".cts", ".svelte", ".coffee", ".elm"} {
		if strings.HasSuffix(path, ext) {
			return true
		}
	}
	sourceTree := hasPathSegment(path, "src")
	if strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".mjs") || strings.HasSuffix(path, ".cjs") {
		return sourceTree || strings.Contains(path, "/node_modules/") || strings.Contains(path, "/.pnpm/")
	}
	if strings.HasSuffix(path, ".css") || strings.HasSuffix(path, ".scss") || strings.HasSuffix(path, ".sass") || strings.HasSuffix(path, ".less") {
		return sourceTree
	}
	return false
}

func hasPathSegment(path, want string) bool {
	for _, segment := range strings.Split(path, "/") {
		if segment == want {
			return true
		}
	}
	return false
}

// Engine 是两个实现共同满足的签名。
type Engine func(src []byte) ([]Request, error)

// Dedup preserves distinct HTTP methods and parameter contracts at one URL.
func Dedup(in []Request) []Request {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]int, len(in))
	out := make([]Request, 0, len(in))
	explicit := make(map[string]bool)
	for _, r := range in {
		if r.Method != "" {
			explicit[r.URL] = true
		}
	}
	for _, r := range in {
		// A bare literal is supporting evidence, not a second GET contract.
		if r.Method == "" && explicit[r.URL] {
			continue
		}
		query := URLQueryParams(r.URL)
		for _, name := range r.QueryParams {
			query = AddParam(query, name)
		}
		r.QueryParams = append([]string(nil), query...)
		queryKey := append([]string(nil), query...)
		sort.Strings(queryKey)
		body := append([]string(nil), r.BodyParams...)
		sort.Strings(body)
		method := strings.ToUpper(r.Method)
		if method == "" {
			method = "GET"
		}
		jsonBody := append([]string(nil), r.JSONBodyParams...)
		sort.Strings(jsonBody)
		encoded, _ := json.Marshal([]any{r.URL, method, r.Kind, queryKey, body, jsonBody, r.Headers, r.StaticRequestBody})
		key := string(encoded)
		if index, ok := seen[key]; ok {
			if out[index].Evidence == EvidenceDataLiteral && r.Evidence != EvidenceDataLiteral || out[index].Conditional && !r.Conditional && r.Evidence == EvidenceCall {
				out[index] = r
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, r)
	}
	return out
}

// SetStaticHeader adds a validated, statically known request header.
func SetStaticHeader(headers map[string]string, name, value string) map[string]string {
	key := canonicalStaticHeaderName(name)
	if key == "" || strings.ContainsAny(value, "\r\n\x00") {
		return headers
	}
	if headers == nil {
		headers = make(map[string]string)
	}
	headers[key] = value
	return headers
}

// AppendStaticHeader appends a validated XHR setRequestHeader value.
func AppendStaticHeader(headers map[string]string, name, value string) map[string]string {
	key := canonicalStaticHeaderName(name)
	if key == "" || strings.ContainsAny(value, "\r\n\x00") {
		return headers
	}
	if headers == nil {
		headers = make(map[string]string)
	}
	if previous, ok := headers[key]; ok {
		headers[key] = previous + ", " + value
	} else {
		headers[key] = value
	}
	return headers
}

func canonicalStaticHeaderName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c)) {
			continue
		}
		return ""
	}
	return http.CanonicalHeaderKey(name)
}

// AddParam 向切片追加不重复的参数名。
func AddParam(dst []string, name string) []string {
	if name == "" {
		return dst
	}
	for _, s := range dst {
		if s == name {
			return dst
		}
	}
	return append(dst, name)
}

// JoinBaseURL applies the static part of common Axios-style baseURL semantics.
// Absolute request URLs keep their authority; relative endpoints are appended
// to the configured base path instead of replacing it.
func JoinBaseURL(baseURL, endpoint string) string {
	baseURL = strings.TrimSpace(baseURL)
	endpoint = strings.TrimSpace(endpoint)
	if baseURL == "" || endpoint == "" || strings.HasPrefix(endpoint, "//") ||
		strings.HasPrefix(strings.ToLower(endpoint), "http://") || strings.HasPrefix(strings.ToLower(endpoint), "https://") {
		return endpoint
	}
	return strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(endpoint, "/")
}

// IsURLConstructor reports whether a callee is the standard URL constructor in a known global context.
func IsURLConstructor(object, name string) bool {
	if name != "URL" {
		return false
	}
	switch object {
	case "", "window", "globalThis", "self":
		return true
	default:
		return false
	}
}

// ResolveURLConstructor statically resolves a URL constructor's input and optional base.
func ResolveURLConstructor(input string, inputCertain bool, base string, baseCertain bool) (string, bool) {
	parsedInput, err := url.Parse(input)
	if err != nil || input == "" {
		return "", false
	}
	if parsedInput.IsAbs() {
		return parsedInput.String(), inputCertain
	}
	if baseCertain {
		parsedBase, err := url.Parse(base)
		if err != nil || !parsedBase.IsAbs() || parsedBase.Host == "" {
			return "", false
		}
		return parsedBase.ResolveReference(parsedInput).String(), inputCertain
	}
	if strings.HasPrefix(input, "/") {
		return input, inputCertain
	}
	return "", false
}

// IsNavigationAssignmentPath recognizes standard browser location assignment targets.
func IsNavigationAssignmentPath(path string) bool {
	for _, location := range []string{"location", "window.location", "document.location", "globalThis.location", "self.location"} {
		if path == location || path == location+".href" {
			return true
		}
	}
	return false
}

// URLQueryParams returns distinct query parameter names in source order.
func URLQueryParams(raw string) []string {
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery == "" {
		return nil
	}
	var params []string
	for _, part := range strings.Split(u.RawQuery, "&") {
		key, _, _ := strings.Cut(part, "=")
		name, err := url.QueryUnescape(key)
		if err != nil || name == "" || name == "EXPR" {
			continue
		}
		params = AddParam(params, name)
	}
	return params
}

// IsSymbolKeyCall recognizes the global Symbol constructor and registry calls.
// Methods with the same name on application objects may still be URL clients.
func IsSymbolKeyCall(object, method string) bool {
	if method == "Symbol" {
		return object == "" || object == "globalThis" || object == "window"
	}
	return object == "Symbol" && method == "for"
}

// IsTranslationKeyCall recognizes dotted keys passed to common localization
// lookup methods. These are labels such as "site.title", not request paths.
func IsTranslationKeyCall(method, raw string) bool {
	switch strings.ToLower(method) {
	case "t", "te", "tc", "$t", "$te", "$tc":
	default:
		return false
	}
	parts := strings.Split(raw, ".")
	if len(parts) < 2 {
		return false
	}
	for _, part := range parts {
		runes := []rune(part)
		if len(runes) == 0 || !(unicode.IsLetter(runes[0]) || runes[0] == '_' || runes[0] == '$') {
			return false
		}
		for _, r := range runes[1:] {
			if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$') {
				return false
			}
		}
	}
	return true
}

// IsSystemFilesystemPath recognizes reserved Unix device and procfs paths
// that can appear in bundled runtimes but are not web routes.
func IsSystemFilesystemPath(raw string) bool {
	path := strings.TrimSpace(raw)
	lower := strings.ToLower(path)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(path, "//") {
		return false
	}
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	path = strings.ToLower(path)
	for _, root := range []string{"/dev", "/proc", "/sys"} {
		if path == root || strings.HasPrefix(path, root+"/") {
			return true
		}
	}
	return false
}

// IsSystemFilesystemCall filters common virtual-filesystem operations when
// their path argument would otherwise look like an HTTP endpoint.
func IsSystemFilesystemCall(method, raw string) bool {
	if !IsSystemFilesystemPath(raw) {
		return false
	}
	switch strings.ToLower(method) {
	case "mkdir", "mkdev", "createdevice", "symlink", "mount", "opendir", "readdir", "readfile", "writefile", "stat", "lstat", "fstat", "access", "chmod", "unlink", "rmdir":
		return true
	default:
		return false
	}
}

// IsInteractionHandler identifies DOM event properties whose callbacks require
// an event context. It does not label ordinary options such as "online".
func IsInteractionHandler(name string) bool {
	switch strings.ToLower(name) {
	case "onclick", "ondblclick", "onchange", "oninput", "onsubmit", "onkeydown", "onkeyup",
		"onmousedown", "onmouseup", "onpointerdown", "onpointerup", "ontouchstart", "ontouchend",
		"onfocus", "onblur", "onmouseover", "onmouseout", "onscroll", "onload", "onerror", "onabort", "onreadystatechange":
		return true
	}
	return false
}
