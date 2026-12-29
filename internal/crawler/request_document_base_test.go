package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"sync"
	"testing"

	"github.com/winezer0/basecrawler/base"
)

func TestDocumentRelativeRequestPathsPreserveContractsAndResourceBases(t *testing.T) {
	document, _ := url.Parse("https://page.test/app/")
	body := `{"name":"blue"}`
	requests := []base.Request{
		{Raw: "./save?mode=preview", Method: "POST", Source: "sourcemap:content", Evidence: "request-call", Headers: map[string]string{"X-Trace": "observed"}, RequestBody: &body, JSONBodyParams: []string{"name"}},
		{Raw: "../items", Source: "js-ast:goja", Evidence: "request-call"},
		{Raw: "part.map", Source: "sourcemap:section", Kind: "resource"},
		{Raw: "module.js", Source: "script", Kind: "chunk"},
		{Raw: "./example", Source: "sourcemap:content", Evidence: "literal"},
		{Raw: "./EXPR", Source: "sourcemap:content", Evidence: "request-call", Confidence: "template"},
		{Raw: "https://explicit.test/known", Source: "sourcemap:content", Evidence: "request-call"},
		{Raw: "/root-path", Source: "js-ast:goja", Evidence: "request-call"},
	}
	got := resolveDocumentRequestURLs(requests, document)
	want := append([]base.Request(nil), requests...)
	want[0].Raw = "https://page.test/app/save?mode=preview"
	want[1].Raw = "https://page.test/items"
	if !reflect.DeepEqual(got, want) || requests[0].Raw != "./save?mode=preview" {
		t.Fatalf("contract/resource mutation: got=%+v input=%+v", got, requests)
	}
	if got := resolveDocumentRequestURLs(requests, nil); !reflect.DeepEqual(got, requests) {
		t.Fatalf("invented document context: %+v", got)
	}
}

func TestSourceMapCallsUseObservedPageBaseButMapLinksUseScriptBase(t *testing.T) {
	for _, href := range []string{"", `<base href="/configured/">`} {
		t.Run(href, func(t *testing.T) {
			var mu sync.Mutex
			counts := map[string]int{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				counts[r.URL.Path]++
				mu.Unlock()
				switch r.URL.Path {
				case "/page/view/":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprintf(w, `%s<script src="/assets/app.js"></script>`, href)
				case "/assets/app.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, "//# sourceMappingURL=maps/app.map\n")
				case "/assets/maps/app.map":
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{"version":3,"sources":["src/a.js"],"sourcesContent":["fetch('./api/items?name=blue');"]}`)
				default:
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{}`)
				}
			}))
			defer server.Close()
			opts := testNoProbeOptions()
			opts.Concurrency = 1
			opts.MaxDepth = 4
			opts.MaxURLs = 12
			crawler, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer crawler.Close()
			if _, err := crawler.Crawl(context.Background(), server.URL+"/page/view/"); err != nil {
				t.Fatal(err)
			}
			want := "/page/view/api/items"
			if href != "" {
				want = "/configured/api/items"
			}
			mu.Lock()
			defer mu.Unlock()
			if counts[want] != 1 || counts["/assets/maps/app.map"] != 1 || counts["/assets/maps/api/items"] != 0 {
				t.Fatalf("wrong resolution chain: %v", counts)
			}
		})
	}
}
