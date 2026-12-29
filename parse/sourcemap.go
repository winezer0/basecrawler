package parse

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"path"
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
	if err := json.Unmarshal(body, &doc); err != nil || doc.Version != 3 {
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
	var helperModules map[string]*sourceMapHelperModule
	helperModulesBuilt := false
	helperBudget := &sourceMapHelperBudget{}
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
		var helperRequests []base.Request
		if !strings.EqualFold(path.Ext(sourceName), ".css") {
			hasCallCandidate := false
			for _, req := range reqs {
				if req.Evidence == "call-candidate" {
					hasCallCandidate = true
					break
				}
			}
			if hasCallCandidate || sourceMapHasStaticImports([]byte(*content)) {
				if !helperModulesBuilt {
					helperModules = sourceMapHelperModules(doc, clientModules)
					helperModulesBuilt = true
				}
				helperRequests = sourceMapResolveImportedHelpers(sourceName, []byte(*content), reqs, opts, helperModules, helperBudget)
			}
		}
		for _, req := range reqs {
			// An imported helper receiving a URL-shaped value is not enough to
			// establish network behavior. Source maps also contain display, label,
			// and formatting helpers; keep only candidates with request evidence.
			if req.Evidence == "call-candidate" {
				continue
			}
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
					req.JSONBodyParams = mergeSourceMapParams(req.JSONBodyParams, literal.JSONBodyParams)
					break
				}
			}
			// Regex fallback has no request-method knowledge. A recognized
			// member call takes precedence over its generic GET literal.
			if req.Source == "js" {
				for _, literal := range literals {
					if literal.Attribute == "api-call" && sourceMapTemplateShape(req.Raw) == sourceMapTemplateShape(literal.Raw) {
						req.Method = literal.Method
						req.JSONBodyParams = mergeSourceMapParams(req.JSONBodyParams, literal.JSONBodyParams)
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
		for _, req := range helperRequests {
			req.Source = "sourcemap:content"
			req.Attribute = "sourcesContent"
			req.Tag = sourceName
			x.add(req)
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
	if req.Method == "" && req.Evidence != "request-call" && req.Evidence != "literal" && req.Confidence != "clue" {
		req.Method = http.MethodGet
	}
	contract, _ := json.Marshal([]any{req.Method, req.Raw, req.Confidence, req.Headers, req.Params, req.JSONBodyParams, req.RequestBody, req.StaticRequestBody})
	key := string(contract)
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

func mergeSourceMapParams(existing, supplemental []string) []string {
	if len(supplemental) == 0 {
		return existing
	}
	out := append([]string(nil), existing...)
	seen := make(map[string]struct{}, len(out)+len(supplemental))
	for _, name := range out {
		seen[name] = struct{}{}
	}
	for _, name := range supplemental {
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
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
