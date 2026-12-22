package parse

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/winezer0/basecrawler/internal/jsast"
)

func TestParseSourceMapLinksHeaderPrecedenceAndLegacyHeader(t *testing.T) {
	body := []byte("//# sourceMappingURL=/maps/annotation.map\n")
	for _, tc := range []struct {
		name       string
		headerName string
		wantAttr   string
	}{
		{name: "standard", headerName: "SourceMap", wantAttr: "SourceMap"},
		{name: "legacy", headerName: "X-SourceMap", wantAttr: "X-SourceMap"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := make(http.Header)
			headers.Set(tc.headerName, "/maps/header.map")
			got, headerPresent := ParseSourceMapLinks(headers, body, Options{}, nil)
			if !headerPresent {
				t.Fatal("expected response map header to be reported")
			}
			if len(got) != 1 {
				t.Fatalf("got %d requests: %+v; annotation must lose to the header", len(got), got)
			}
			if got[0].Raw != "/maps/header.map" || got[0].Method != http.MethodGet || got[0].Attribute != tc.wantAttr {
				t.Fatalf("got %+v, want the %s map request", got[0], tc.wantAttr)
			}
		})
	}
}

func TestParseSourceMapLinksHeaderPrecedenceWhenBothHeadersExist(t *testing.T) {
	headers := make(http.Header)
	headers.Set("SourceMap", "/maps/standard.map")
	headers.Set("X-SourceMap", "/maps/legacy.map")
	got, headerPresent := ParseSourceMapLinks(headers, nil, Options{}, nil)
	if !headerPresent || len(got) != 1 || got[0].Raw != "/maps/standard.map" {
		t.Fatalf("got headerPresent=%t requests=%+v, want only standard SourceMap", headerPresent, got)
	}
}

func TestParseSourceMapLinksInlineBase64PreservesRequestContracts(t *testing.T) {
	content := `fetch("/api/inline?view=source-map");
const options = {method: "POST", headers: {"X-Map-Case": "inline"}, body: JSON.stringify({item: "one"})};
fetch("/api/inline/submit", options);`
	mapBody := sourceMapLinksTestDocument(t, content)
	dataURL := "data:application/json;charset=utf-8;base64," + base64.StdEncoding.EncodeToString(mapBody)
	body := []byte("var app = true; //# sourceMappingURL=" + dataURL + "\n")

	opts := Options{JSMode: JSModeAST, JSExtract: jsast.Auto}
	got, headerPresent := ParseSourceMapLinks(nil, body, opts, nil)
	if headerPresent {
		t.Fatal("no map header was present")
	}
	assertSourceMapLinkContract(t, got, "/api/inline?view=source-map", "/api/inline/submit")
}

func TestParseSourceMapLinksInlinePercentEncodedAndDataHeader(t *testing.T) {
	content := `fetch("/api/inline-percent?view=source-map");`
	mapBody := sourceMapLinksTestDocument(t, content)
	dataURL := "data:application/json," + url.PathEscape(string(mapBody))
	body := []byte("body{background:url(https://example.test/x.png)} /*# sourceMappingURL=" + dataURL + " */")
	opts := Options{JSMode: JSModeAST, JSExtract: jsast.Auto}
	got, headerPresent := ParseSourceMapLinks(nil, body, opts, nil)
	if headerPresent {
		t.Fatal("no map header was present")
	}
	if !containsSourceMapRequest(got, "/api/inline-percent?view=source-map", http.MethodGet) {
		t.Fatalf("percent-encoded inline map request was not parsed: %+v", got)
	}

	headers := make(http.Header)
	headers.Set("SourceMap", "data:application/json;base64,"+base64.StdEncoding.EncodeToString(mapBody))
	got, headerPresent = ParseSourceMapLinks(headers, nil, opts, nil)
	if !headerPresent || !containsSourceMapRequest(got, "/api/inline-percent?view=source-map", http.MethodGet) {
		t.Fatalf("inline map in SourceMap header was not parsed: headerPresent=%t requests=%+v", headerPresent, got)
	}
}

func TestParseSourceMapLinksInlineRejectsMalformedOrUnboundedData(t *testing.T) {
	for _, tc := range []struct {
		name string
		body []byte
	}{
		{name: "wrong media type", body: []byte("//# sourceMappingURL=data:text/plain;base64,eyJ2ZXJzaW9uIjozfQ==\n")},
		{name: "invalid base64", body: []byte("//# sourceMappingURL=data:application/json;base64,%%%\n")},
		{name: "oversized reference", body: []byte("//# sourceMappingURL=data:application/json;base64," + strings.Repeat("A", maxInlineSourceMapReferenceBytes+1) + "\n")},
		{name: "string literal decoy", body: []byte("const note = \"//# sourceMappingURL=data:application/json;base64,eyJ2ZXJzaW9uIjozfQ==\";\n")},
		{name: "template string decoy", body: []byte("const note = `//# sourceMappingURL=data:application/json;base64,eyJ2ZXJzaW9uIjozfQ==`;\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := ParseSourceMapLinks(nil, tc.body, Options{}, nil)
			if len(got) != 0 {
				t.Fatalf("unexpected requests from invalid or non-comment input: %+v", got)
			}
		})
	}
}

func sourceMapLinksTestDocument(t *testing.T, content string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"version":        3,
		"sources":        []string{"src/inline-client.ts"},
		"sourcesContent": []string{content},
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func assertSourceMapLinkContract(t *testing.T, requests []Request, getURL, postURL string) {
	t.Helper()
	if !containsSourceMapRequest(requests, getURL, http.MethodGet) {
		t.Fatalf("GET %s was not recovered: %+v", getURL, requests)
	}
	postFound := false
	for _, request := range requests {
		if request.Raw == postURL && request.Method == http.MethodPost {
			postFound = true
			if len(request.JSONBodyParams) != 1 || request.JSONBodyParams[0] != "item" || request.Headers["X-Map-Case"] != "inline" {
				t.Fatalf("POST contract was not preserved: %+v", request)
			}
		}
	}
	if !postFound {
		t.Fatalf("POST %s contract was not recovered: %+v", postURL, requests)
	}
}

func containsSourceMapRequest(requests []Request, raw, method string) bool {
	for _, request := range requests {
		if request.Raw == raw && request.Method == method && strings.HasPrefix(request.Source, "sourcemap:content") {
			return true
		}
	}
	return false
}
