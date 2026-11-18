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
	return bytes.Contains(head, []byte(`"sources"`)) && bytes.Contains(head, []byte(`"version"`))
}

type sourceMapDoc struct {
	Version        int       `json:"version"`
	SourceRoot     string    `json:"sourceRoot"`
	Sources        []string  `json:"sources"`
	SourcesContent []*string `json:"sourcesContent"`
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
	var doc sourceMapDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil
	}
	if len(doc.Sources) == 0 && len(doc.SourcesContent) == 0 {
		return nil
	}
	if opts.Limits == nil {
		opts.Limits = limits
	}

	capHint := len(doc.SourcesContent)
	if len(doc.Sources) > capHint {
		capHint = len(doc.Sources)
	}
	if capHint > maxSourceMapEntries {
		capHint = maxSourceMapEntries
	}
	out := make([]base.Request, 0, capHint)
	seen := make(map[string]struct{}, capHint)
	candidates := 0
	add := func(req base.Request) {
		req.Raw = strings.TrimSpace(req.Raw)
		if req.Raw == "" {
			return
		}
		if req.Method == "" {
			req.Method = http.MethodGet
		}
		key := req.Method + "\x00" + req.Raw + "\x00" + req.Confidence
		if _, duplicate := seen[key]; duplicate {
			return
		}
		seen[key] = struct{}{}
		candidates++
		if len(out) < maxSourceMapEntries {
			out = append(out, req)
		}
	}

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

		var reqs []base.Request
		if strings.EqualFold(path.Ext(sourceName), ".css") {
			reqs = FromCSS(*content)
		} else {
			reqs = FromJS(*content, opts)
		}
		for _, req := range reqs {
			req.Source = "sourcemap:content"
			req.Attribute = "sourcesContent"
			req.Tag = sourceName
			add(req)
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
		add(base.Request{
			Raw: candidate, Method: http.MethodGet,
			Source: "sourcemap", Attribute: "sources", Tag: "sourcemap",
		})
	}

	if limits != nil {
		limits.Record(base.NewLimitEvent(base.LimitSourceMap, candidates, len(out)))
	}
	return out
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
