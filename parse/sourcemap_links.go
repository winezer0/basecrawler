package parse

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsext"
)

const (
	maxInlineSourceMapReferenceBytes = 2 << 20
	maxInlineSourceMapDecodedBytes   = 2 << 20
	maxInlineSourceMapReferences     = 8
)

type inlineSourceMapBudget struct {
	referenceBytes int
	decodedBytes   int
}

// ParseSourceMapLinks extracts external links and bounded inline maps from a
// JavaScript or CSS response. A SourceMap response header takes precedence over
// sourceMappingURL annotations, as defined by ECMA-426. The bool reports whether
// a SourceMap or legacy X-SourceMap header was present.
func ParseSourceMapLinks(headers http.Header, source []byte, opts Options, limits *base.LimitReport) ([]base.Request, bool) {
	values, headerName, headerPresent := sourceMapHeaderValues(headers)
	if headerPresent {
		var out []base.Request
		budget := inlineSourceMapBudget{
			referenceBytes: maxInlineSourceMapReferenceBytes,
			decodedBytes:   maxInlineSourceMapDecodedBytes,
		}
		for _, value := range values {
			raw := strings.TrimSpace(value)
			if raw == "" {
				continue
			}
			if strings.HasPrefix(strings.ToLower(raw), "data:") {
				appendInlineSourceMap(&out, []byte(raw), opts, limits, &budget)
				continue
			}
			if !isSourceMapExternalReference(raw) {
				continue
			}
			out = append(out, base.Request{
				Raw: raw, Method: http.MethodGet, Source: "sourcemap", Attribute: headerName,
			})
		}
		return out, true
	}

	out := SourceMapRequests(source)
	budget := inlineSourceMapBudget{
		referenceBytes: maxInlineSourceMapReferenceBytes,
		decodedBytes:   maxInlineSourceMapDecodedBytes,
	}
	seen := make(map[string]struct{})
	for _, reference := range sourceMapDataURLReferences(source) {
		key := string(reference)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		appendInlineSourceMap(&out, reference, opts, limits, &budget)
	}
	return out, false
}

func sourceMapHeaderValues(headers http.Header) ([]string, string, bool) {
	if values := headers.Values("SourceMap"); values != nil {
		return values, "SourceMap", true
	}
	if values := headers.Values("X-SourceMap"); values != nil {
		return values, "X-SourceMap", true
	}
	return nil, "", false
}

func isSourceMapExternalReference(raw string) bool {
	return jsext.IsUsableSourceMapReference(raw)
}

func appendInlineSourceMap(out *[]base.Request, reference []byte, opts Options, limits *base.LimitReport, budget *inlineSourceMapBudget) {
	if len(reference) == 0 || len(reference) > budget.referenceBytes || len(reference) > budget.decodedBytes {
		return
	}
	budget.referenceBytes -= len(reference)
	body, ok := decodeSourceMapDataURL(reference, budget.decodedBytes)
	if !ok {
		return
	}
	budget.decodedBytes -= len(body)
	*out = append(*out, FromSourceMapWithOptionsAndLimits(body, opts, limits)...)
}

func decodeSourceMapDataURL(reference []byte, maxDecodedBytes int) ([]byte, bool) {
	comma := bytes.IndexByte(reference, ',')
	if comma < 0 {
		return nil, false
	}
	metadata := strings.Split(strings.ToLower(strings.TrimSpace(string(reference[:comma]))), ";")
	if len(metadata) == 0 || strings.TrimSpace(metadata[0]) != "data:application/json" {
		return nil, false
	}
	base64Encoded := false
	for _, parameter := range metadata[1:] {
		if strings.TrimSpace(parameter) == "base64" {
			base64Encoded = true
		}
	}
	payload := reference[comma+1:]
	if base64Encoded {
		decoder := base64.NewDecoder(base64.StdEncoding.Strict(), bytes.NewReader(payload))
		body, err := io.ReadAll(io.LimitReader(decoder, int64(maxDecodedBytes)+1))
		if err != nil || len(body) > maxDecodedBytes {
			return nil, false
		}
		return body, true
	}
	decoded, err := url.PathUnescape(string(payload))
	if err != nil || len(decoded) > maxDecodedBytes {
		return nil, false
	}
	return []byte(decoded), true
}

func sourceMapDataURLReferences(body []byte) [][]byte {
	markers := [][]byte{
		[]byte("//# sourceMappingURL="), []byte("//@ sourceMappingURL="),
		[]byte("/*# sourceMappingURL="), []byte("/*@ sourceMappingURL="),
	}
	out := make([][]byte, 0, 1)
	for offset := 0; offset < len(body) && len(out) < maxInlineSourceMapReferences; {
		if body[offset] == '\'' || body[offset] == '"' || body[offset] == '`' {
			offset = skipSourceMapQuotedText(body, offset)
			continue
		}

		matched := false
		for _, marker := range markers {
			if !bytes.HasPrefix(body[offset:], marker) {
				continue
			}

			valueEnd := len(body)
			if bytes.HasPrefix(marker, []byte("/*")) {
				if end := bytes.Index(body[offset+len(marker):], []byte("*/")); end >= 0 {
					valueEnd = offset + len(marker) + end
				}
			} else if end := bytes.IndexByte(body[offset:], '\n'); end >= 0 {
				valueEnd = offset + end
			}

			value := bytes.TrimSpace(body[offset+len(marker) : valueEnd])
			if end := bytes.IndexAny(value, " \t\r"); end >= 0 {
				value = value[:end]
			}
			value = bytes.Trim(value, "\"'")
			if bytes.HasPrefix(bytes.ToLower(value), []byte("data:")) {
				out = append(out, value)
			}

			offset = valueEnd
			if bytes.HasPrefix(marker, []byte("/*")) && offset+1 < len(body) && body[offset] == '*' && body[offset+1] == '/' {
				offset += 2
			}
			matched = true
			break
		}
		if !matched {
			offset++
		}
	}
	return out
}

func skipSourceMapQuotedText(body []byte, start int) int {
	quote := body[start]
	for i := start + 1; i < len(body); i++ {
		switch body[i] {
		case '\\':
			i++
		case quote:
			return i + 1
		case '\n', '\r':
			if quote != '`' {
				return i + 1
			}
		}
	}
	return len(body)
}
