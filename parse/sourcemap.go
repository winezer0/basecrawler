package parse

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/winezer0/basecrawler/base"
)

// maxSourceMapEntries bounds the number of URL candidates emitted per map.
const maxSourceMapEntries = 2000

// LooksLikeSourceMap identifies a map by its extension or its v3 JSON fields.
func LooksLikeSourceMap(path string, body []byte) bool {
	if strings.HasSuffix(strings.ToLower(path), ".map") {
		return true
	}
	if len(body) < 16 {
		return false
	}
	head := body
	if len(head) > 512 {
		head = head[:512]
	}
	return bytes.Contains(head, []byte(`"version"`)) &&
		(bytes.Contains(head, []byte(`"sources"`)) || bytes.Contains(head, []byte(`"sections"`)))
}

type sourceMapDoc struct {
	Version        int                `json:"version"`
	SourceRoot     string             `json:"sourceRoot"`
	Sources        []string           `json:"sources"`
	SourcesContent []*string          `json:"sourcesContent"`
	Sections       []sourceMapSection `json:"sections"`
}

type sourceMapSection struct {
	Map json.RawMessage `json:"map"`
	URL string          `json:"url"`
}

type sourceMapExtractor struct {
	out        []base.Request
	seen       map[string]struct{}
	seenRaw    map[string]struct{}
	seenShapes map[string]bool
	candidates int
}

// FromSourceMap extracts URL candidates from embedded source code and source names.
func FromSourceMap(body []byte) []base.Request {
	return fromSourceMap(body, Options{}, nil)
}

// FromSourceMapWithLimits records candidate truncation in the supplied report.
func FromSourceMapWithLimits(body []byte, r *base.LimitReport) []base.Request {
	return fromSourceMap(body, Options{}, r)
}

// FromSourceMapWithOptionsAndLimits reuses the crawler's JS parser configuration.
func FromSourceMapWithOptionsAndLimits(body []byte, opts Options, r *base.LimitReport) []base.Request {
	return fromSourceMap(body, opts, r)
}

func fromSourceMap(body []byte, opts Options, limits *base.LimitReport) []base.Request {
	if opts.Limits == nil {
		opts.Limits = limits
	}
	x := &sourceMapExtractor{
		seen:       make(map[string]struct{}),
		seenRaw:    make(map[string]struct{}),
		seenShapes: make(map[string]bool),
	}
	x.parse(body, opts, 0)
	if limits != nil {
		limits.Record(base.NewLimitEvent(base.LimitSourceMap, x.candidates, len(x.out)))
	}
	return x.out
}

const (
	maxSourceMapDepth    = 8
	maxSourceMapSections = 256
)

func (x *sourceMapExtractor) parse(body []byte, opts Options, depth int) {
	var doc sourceMapDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return
	}
	if len(doc.Sections) > 0 {
		if depth >= maxSourceMapDepth {
			x.candidates++
			return
		}
		limit := len(doc.Sections)
		if limit > maxSourceMapSections {
			limit = maxSourceMapSections
		}
		for _, section := range doc.Sections[:limit] {
			switch {
			case len(section.Map) > 0:
				x.parse(section.Map, opts, depth+1)
			case usableSourceMapSectionURL(section.URL):
				x.add(base.Request{
					Raw: section.URL, Method: http.MethodGet,
					Source: "sourcemap:section", Attribute: "section", Kind: "resource",
				})
			}
		}
		if limit < len(doc.Sections) {
			x.candidates += len(doc.Sections) - limit
		}
		return
	}
	if len(doc.Sources) == 0 && len(doc.SourcesContent) == 0 {
		return
	}

	var literalCandidates []base.Request
	clientModules := mapClientModules(doc)
	for i, content := range doc.SourcesContent {
		if content == nil || strings.TrimSpace(*content) == "" {
			continue
		}
		sourceName := ""
		if i < len(doc.Sources) {
			sourceName = doc.Sources[i]
		}
		if isDependencySource(sourceName) || isWebpackRuntimeSource(sourceName) {
			continue
		}

		var reqs, literals []base.Request
		if strings.EqualFold(path.Ext(sourceName), ".css") {
			reqs = FromCSS(*content)
		} else {
			reqs = FromJS(*content, opts)
			literals = sourceMapAPILiterals(*content, sourceName)
		}
		for _, req := range reqs {
			// sourcesContent contains original source modules. Their import
			// specifiers describe the bundler's source graph, not necessarily
			// deployed HTTP chunks; the generated bundle is where fetchable
			// chunks are discovered. Keep request/API evidence from these sources.
			if req.Kind == "chunk" {
				continue
			}
			for _, literal := range literals {
				if sourceMapSameShape(req.Raw, literal.Raw) &&
					(literal.Attribute == "api-literal" || literal.Method == req.Method) {
					// Preserve the AST method and parameters; recover the variable
					// names that the AST's EXPR representation no longer carries.
					req.Raw = literal.Raw
					req.JSONBodyParams = append([]string(nil), literal.JSONBodyParams...)
					break
				}
			}
			// Regex fallback has no request-method knowledge. A recognized
			// member call takes precedence over its generic GET literal.
			if req.Source == "js" {
				for _, literal := range literals {
					if literal.Attribute == "api-call" && sourceMapTemplateShape(req.Raw) == sourceMapTemplateShape(literal.Raw) {
						req.Method = literal.Method
						req.JSONBodyParams = append([]string(nil), literal.JSONBodyParams...)
						break
					}
				}
			}
			req.Source = "sourcemap:content"
			req.Attribute = "sourcesContent"
			req.Tag = sourceName
			for _, bound := range bindMapClient(req, clientModules[path.Clean(strings.ReplaceAll(sourceName, `\`, "/"))]) {
				x.add(bound)
			}
		}
		literalCandidates = append(literalCandidates, literals...)
	}

	// AST extraction combines expressions and understands request methods, while
	// its strictness can miss standalone endpoint literals in unusual syntax.
	// Recover only API/version-prefixed string literals here; do not union the
	// broad JS regex results, which also include ordinary frontend routes.
	for _, req := range literalCandidates {
		key := req.Method + "\x00" + sourceMapTemplateShape(req.Raw)
		if _, alreadyFound := x.seenRaw[key]; alreadyFound {
			continue
		}
		if req.Attribute == "api-literal" {
			if x.seenShapes[sourceMapTemplateShape(req.Raw)] {
				continue
			}
		}
		for _, bound := range bindMapClient(req, clientModules[path.Clean(strings.ReplaceAll(req.Tag, `\`, "/"))]) {
			x.add(bound)
		}
	}

	for i, source := range doc.Sources {
		if i < len(doc.SourcesContent) && doc.SourcesContent[i] != nil && strings.TrimSpace(*doc.SourcesContent[i]) != "" {
			continue
		}
		if isDependencySource(source) || isWebpackRuntimeSource(source) {
			continue
		}
		candidate, ok := normalizeSourcePath(source, doc.SourceRoot)
		if !ok {
			continue
		}
		x.add(base.Request{
			Raw: candidate, Method: http.MethodGet,
			Source: "sourcemap", Attribute: "sources", Tag: "sourcemap",
		})
	}
}

func (x *sourceMapExtractor) add(req base.Request) {
	req.Raw = strings.TrimSpace(req.Raw)
	if req.Raw == "" {
		return
	}
	if req.Method == "" {
		req.Method = http.MethodGet
	}
	key := req.Method + "\x00" + req.Raw + "\x00" + req.Confidence
	if _, duplicate := x.seen[key]; duplicate {
		return
	}
	x.seen[key] = struct{}{}
	shape := sourceMapTemplateShape(req.Raw)
	x.seenRaw[req.Method+"\x00"+shape] = struct{}{}
	x.seenShapes[shape] = true
	x.candidates++
	if len(x.out) < maxSourceMapEntries {
		x.out = append(x.out, req)
	}
}

func usableSourceMapSectionURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" && !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	return true
}

// sourceMapAPILiterals recovers literal API paths that an AST extractor may
// miss. The JS lexer keeps comments and regular-expression bodies out of the
// candidate stream. Named templates remain emit-only in the crawl queue and
// are passed to the CLI's automatic testfill stage.
func sourceMapAPILiterals(content, sourceName string) []base.Request {
	src := []byte(content)
	lexer := NewLexer(src)
	var tokens []Token
	for token := lexer.Next(); token.Kind != TokEOF; token = lexer.Next() {
		if token.Kind != TokComment {
			tokens = append(tokens, token)
		}
	}
	seen := make(map[string]struct{})
	var out []base.Request
	for index, token := range tokens {
		if token.Kind != TokString && token.Kind != TokTemplate {
			continue
		}
		// A concatenated fragment is not a complete endpoint. The AST path
		// recovers the full expression; emitting this fragment sends a bogus
		// extra test request to the prefix directory.
		if index+1 < len(tokens) && tokens[index+1].Text(src) == "+" || index > 0 && tokens[index-1].Text(src) == "+" {
			continue
		}
		raw := normalizeSourceMapLiteral(token.Value(src))
		raw = recoverSearchParams(raw, tokens[:index], src)
		dynamic := false
		if strings.Contains(raw, "${") {
			var ok bool
			raw, ok = replaceSourceMapExpressions(raw)
			if !ok {
				continue
			}
			dynamic = true
		}
		raw = strings.TrimSpace(raw)
		if !sourceMapAPIPath(raw) || strings.ContainsAny(raw, "\r\n\t ") || len(raw) > 2048 {
			continue
		}
		if sourceMapPathHasTemplate(raw) {
			dynamic = true
		}
		pathPart := raw
		if i := strings.IndexAny(pathPart, "?#"); i >= 0 {
			pathPart = pathPart[:i]
		}
		first := strings.SplitN(strings.TrimPrefix(pathPart, "/"), "/", 2)[0]
		prefixOnly := pathPart == "/"+first+"/" &&
			(strings.EqualFold(first, "api") || sourceMapVersionRoot(pathPart))
		if prefixOnly {
			continue
		}
		if base.IsStaticAsset(raw) {
			continue
		}
		method := sourceMapCallMethod(tokens, index, src)
		attribute := "api-call"
		confidence := ""
		evidence := "request-call"
		if method == "" {
			method, attribute = http.MethodGet, "api-literal"
			// A bare endpoint-looking string has no reliable request method or
			// evidence that it is sent at runtime. Keep it as a clue; a recognized
			// request call above remains schedulable and carries its actual method.
			confidence = "clue"
			evidence = "literal"
		}
		key := method + "\x00" + raw
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		if dynamic {
			confidence = "template"
		} else if attribute == "api-literal" {
			confidence = "clue"
		}
		out = append(out, base.Request{
			Raw: raw, Method: method,
			Source: "sourcemap:content", Attribute: attribute, Tag: sourceName,
			Confidence: confidence, Evidence: evidence,
			JSONBodyParams: sourceMapJSONKeys(tokens, index, src, method),
		})
	}
	return out
}

func sourceMapJSONKeys(tokens []Token, index int, src []byte, method string) []string {
	if method != "POST" && method != "PUT" && method != "PATCH" {
		return nil
	}
	if index+2 >= len(tokens) || tokens[index+1].Text(src) != "," || tokens[index+2].Text(src) != "{" {
		return nil
	}
	var keys []string
	depth, expectKey := 1, true
	for i := index + 3; i < len(tokens) && depth > 0; i++ {
		token := tokens[i]
		text := token.Text(src)
		if depth == 1 && expectKey && (token.Kind == TokIdent || token.Kind == TokString) && i+1 < len(tokens) {
			next := tokens[i+1].Text(src)
			if next == ":" || next == "," || next == "}" {
				name := token.Value(src)
				found := false
				for _, key := range keys {
					if key == name {
						found = true
					}
				}
				if !found {
					keys = append(keys, name)
				}
			}
			expectKey = false
		}
		switch text {
		case "{", "[", "(":
			depth++
		case "}", "]", ")":
			depth--
		case ",":
			if depth == 1 {
				expectKey = true
			}
		}
	}
	return keys
}

func normalizeSourceMapLiteral(value string) string {
	replacer := strings.NewReplacer(
		`\/`, `/`,
		`\x2f`, `/`, `\x2F`, `/`,
		`\u002f`, `/`, `\u002F`, `/`,
	)
	return replacer.Replace(value)
}

func replaceSourceMapExpressions(value string) (string, bool) {
	var out strings.Builder
	for i := 0; i < len(value); {
		if i+1 >= len(value) || value[i] != '$' || value[i+1] != '{' {
			out.WriteByte(value[i])
			i++
			continue
		}
		depth := 1
		j := i + 2
		for ; j < len(value) && depth > 0; j++ {
			switch value[j] {
			case '\\':
				j++
			case '{':
				depth++
			case '}':
				depth--
			}
		}
		if depth != 0 {
			return "", false
		}
		expression := strings.TrimSpace(value[i+2 : j-1])
		if sourceMapVariable.MatchString(expression) {
			parts := strings.Split(expression, ".")
			out.WriteString("{" + parts[len(parts)-1] + "}")
		} else {
			out.WriteString("EXPR")
		}
		i = j
	}
	return out.String(), true
}

var sourceMapVariable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*$`)
var sourceMapNamedSlot = regexp.MustCompile(`\{[A-Za-z_][A-Za-z0-9_]*\}`)

func sourceMapTemplateShape(raw string) string {
	return sourceMapNamedSlot.ReplaceAllString(raw, "EXPR")
}

func sourceMapSameShape(ast, literal string) bool {
	if sourceMapTemplateShape(ast) == sourceMapTemplateShape(literal) {
		return true
	}
	if strings.HasSuffix(ast, "?EXPR") {
		return sourceMapTemplateShape(strings.SplitN(ast, "?", 2)[0]) == sourceMapTemplateShape(strings.SplitN(literal, "?", 2)[0])
	}
	return false
}

// Recognize obj.post<T>('/api/...') without executing TypeScript. This is
// deliberately limited to an explicit HTTP member call and its first argument.
func sourceMapCallMethod(tokens []Token, index int, src []byte) string {
	i := index - 1
	if i < 0 || tokens[i].Text(src) != "(" {
		return ""
	}
	i--
	if i >= 0 && tokens[i].Text(src) == ">" {
		depth := 1
		for i--; i >= 0 && depth > 0; i-- {
			switch tokens[i].Text(src) {
			case ">":
				depth++
			case "<":
				depth--
			}
		}
		if depth != 0 {
			return ""
		}
	}
	if i < 2 || tokens[i].Kind != TokIdent || tokens[i-1].Text(src) != "." {
		return ""
	}
	method := strings.ToUpper(tokens[i].Text(src))
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return method
	}
	return ""
}

func sourceMapAPIPath(raw string) bool {
	if !strings.HasPrefix(raw, "/") {
		return false
	}
	pathPart := raw
	if i := strings.IndexAny(pathPart, "?#"); i >= 0 {
		pathPart = pathPart[:i]
	}
	first := strings.SplitN(strings.TrimPrefix(pathPart, "/"), "/", 2)[0]
	if strings.EqualFold(first, "api") {
		return true
	}
	return sourceMapVersionRoot(pathPart)
}

func sourceMapVersionRoot(pathPart string) bool {
	first := strings.SplitN(strings.TrimPrefix(pathPart, "/"), "/", 2)[0]
	if len(first) < 2 || first[0] != 'v' && first[0] != 'V' {
		return false
	}
	for _, ch := range first[1:] {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

func sourceMapPathHasTemplate(raw string) bool {
	if strings.ContainsAny(raw, "{}*") || strings.Contains(raw, "EXPR") {
		return true
	}
	pathPart := raw
	if i := strings.IndexAny(pathPart, "?#"); i >= 0 {
		pathPart = pathPart[:i]
	}
	for _, segment := range strings.Split(pathPart, "/") {
		if len(segment) > 1 && segment[0] == ':' {
			return true
		}
	}
	return false
}

func isDependencySource(source string) bool {
	return strings.Contains(strings.ToLower(source), "node_modules")
}

func isWebpackRuntimeSource(source string) bool {
	u, err := url.Parse(strings.TrimSpace(source))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme == "webpack" || scheme == "webpack-internal") &&
		(strings.EqualFold(u.Host, "webpack") || strings.EqualFold(u.Host, "webpack-internal")) {
		return true
	}
	return false
}

// normalizeSourcePath converts only source names that can be resolved safely.
// Relative build paths without an HTTP sourceRoot are intentionally skipped.
func normalizeSourcePath(source, root string) (string, bool) {
	source = strings.TrimSpace(source)
	if source == "" || isDependencySource(source) || isWebpackRuntimeSource(source) {
		return "", false
	}

	if sourceURL, err := url.Parse(source); err == nil && sourceURL.IsAbs() {
		switch strings.ToLower(sourceURL.Scheme) {
		case "http", "https":
			return sourceURL.String(), true
		case "webpack", "webpack-internal":
			return normalizeWebpackPath(sourceURL)
		default:
			return "", false
		}
	}

	if root != "" {
		root = strings.TrimSpace(root)
		rootURL, err := url.Parse(root)
		if err == nil && (strings.EqualFold(rootURL.Scheme, "http") || strings.EqualFold(rootURL.Scheme, "https")) {
			rootURL.Path = path.Clean(strings.TrimRight(rootURL.Path, "/") + "/" + strings.TrimLeft(source, "/"))
			return rootURL.String(), true
		}
		if strings.HasPrefix(root, "/") {
			return path.Clean(strings.TrimRight(root, "/") + "/" + strings.TrimLeft(source, "/")), true
		}
		lowerRoot := strings.ToLower(root)
		if strings.HasPrefix(lowerRoot, "webpack://") || strings.HasPrefix(lowerRoot, "webpack-internal://") {
			combined := strings.TrimRight(root, "/") + "/" + strings.TrimLeft(source, "/")
			return normalizeSourcePath(combined, "")
		}
	}

	if strings.HasPrefix(source, "/") {
		return path.Clean(source), true
	}
	return "", false
}

func normalizeWebpackPath(sourceURL *url.URL) (string, bool) {
	if sourceURL == nil || sourceURL.Path == "" || isWebpackRuntimeSource(sourceURL.String()) {
		return "", false
	}
	clean := path.Clean("/" + strings.TrimLeft(sourceURL.Path, "/"))
	if clean == "/" || clean == "/." {
		return "", false
	}
	return clean, true
}
