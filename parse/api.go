package parse

import (
	"bytes"
	"net/http"
	"net/url"

	"github.com/winezer0/basecrawler/base"
	"golang.org/x/net/html"
)

// ParseHTML parses a complete HTML document and extracts its URL candidates.
func ParseHTML(src []byte, opts Options) ([]Request, error) {
	doc, err := html.Parse(bytes.NewReader(src))
	if err != nil {
		return nil, err
	}
	return ParseHTMLNode(doc, opts), nil
}

// ParseHTMLNode extracts candidates from an already parsed HTML document.
func ParseHTMLNode(doc *html.Node, opts Options) []Request {
	return FromHTML(doc, opts)
}

// ParseJS extracts URL and API candidates from JavaScript source.
func ParseJS(src []byte, opts Options) []Request {
	return FromJS(string(src), opts)
}

// ParseHeaders extracts URL candidates from HTTP response headers.
func ParseHeaders(headers http.Header) []Request {
	return FromHeaders(headers)
}

// ParseCurlCommands extracts curl snippets from an HTML document.
func ParseCurlCommands(doc *html.Node) []CurlCommand {
	return CurlCommands(doc)
}

// ParseCSS extracts url(...) references from CSS source.
func ParseCSS(src []byte) []Request {
	return FromCSS(string(src))
}

// ParseJSON extracts URL candidates from a JSON response body.
func ParseJSON(body []byte) []Request {
	return FromJSON(body)
}

// ParseJSONPagination infers the next URL from common pagination response shapes.
func ParseJSONPagination(body []byte, current *url.URL) []Request {
	return FromJSONPagination(body, current)
}

// ParseInlineJSON extracts candidates from a framework hydration payload.
func ParseInlineJSON(payload, kind string) []Request {
	return FromInlineJSON(payload, kind)
}

// ParseNextFlight extracts URL candidates from a Next.js Flight payload.
func ParseNextFlight(script string) []Request {
	return FromNextFlight(script)
}

// ParseOpenAPI extracts endpoint templates from an OpenAPI or Swagger document.
func ParseOpenAPI(body []byte) []Request {
	return FromOpenAPI(body)
}

// ParseSourceMap extracts source paths from a source map document.
func ParseSourceMap(body []byte) []Request {
	return FromSourceMap(body)
}

// ParseSourceMapURLReferences extracts JS/CSS sourceMappingURL declarations.
// The referenced source map JSON is parsed separately with ParseSourceMap.
func ParseSourceMapURLReferences(src []byte) []Request {
	return sourceMapURLReferences(string(src))
}

// ParseSourceMapWithLimits extracts source paths and records parser limits.
func ParseSourceMapWithLimits(body []byte, limits *base.LimitReport) []Request {
	return FromSourceMapWithLimits(body, limits)
}

// ParseSourceMapWithOptionsAndLimits parses embedded source code with the crawler's JS settings.
func ParseSourceMapWithOptionsAndLimits(body []byte, opts Options, limits *base.LimitReport) []Request {
	return FromSourceMapWithOptionsAndLimits(body, opts, limits)
}

// ParseBundle statically recovers chunk and frontend route candidates.
func ParseBundle(src []byte, opts Options) BundleResult {
	if !opts.ChunkRecover {
		return BundleResult{}
	}
	prepared := prepareJS(string(src), opts)
	return parseBundleWithLiteralIDs([]byte(prepared), prepared == string(src))
}
