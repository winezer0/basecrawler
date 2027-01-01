package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sync"
	"testing"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/fetcher"
)

func TestDataContextRequiresUnambiguousPageEvidence(t *testing.T) {
	for _, tc := range []struct {
		paths []string
		want  int
	}{
		{[]string{"/tutorials/first-app"}, 2},
		{[]string{"/other/first-app"}, 1},
		{[]string{"/tutorials/first-app", "/tutorials/second-app"}, 1},
	} {
		opts := DefaultOptions()
		c, err := New(opts)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range tc.paths {
			u, _ := url.Parse("https://example.test" + path)
			c.routeContexts = append(c.routeContexts, u)
		}
		resource, _ := url.Parse("https://example.test/main.js")
		rows := c.expandDataContext([]base.Request{{Raw: "/assets/tutorials/EXPR/metadata.json", Method: "GET", Confidence: "template"}}, resource, "")
		c.Close()
		if len(rows) != tc.want {
			t.Fatalf("%v: %+v", tc.paths, rows)
		}
		if len(rows) == 2 && rows[1].Raw != "https://example.test/assets/tutorials/first-app/metadata.json" {
			t.Fatalf("wrong context: %+v", rows)
		}
	}
}

func TestAPIRequestPathUsesOnlyUnambiguousObservedRouteValues(t *testing.T) {
	tests := []struct {
		name   string
		paths  []string
		method string
		want   string
	}{
		{name: "one observed value", paths: []string{"/items/item-01"}, method: "GET", want: "https://example.test/api/items/item-01"},
		{name: "ambiguous observed values", paths: []string{"/items/item-01", "/items/item-02"}, method: "GET"},
		{name: "unobserved write contract", paths: []string{"/items/item-01"}, method: "POST"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := New(DefaultOptions())
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			for _, path := range tc.paths {
				u, _ := url.Parse("https://example.test" + path)
				c.rememberRouteContext(u)
			}
			resource, _ := url.Parse("https://example.test/assets/app.js")
			request := base.Request{Raw: "/api/items/EXPR", Method: tc.method, Evidence: "request-call", Confidence: "template"}
			got := c.expandDataContext([]base.Request{request}, resource, "")
			if tc.want == "" {
				if len(got) != 1 {
					t.Fatalf("unexpected expansion from %v: %+v", tc.paths, got)
				}
				return
			}
			if len(got) != 2 || got[1].Raw != tc.want || got[1].Method != tc.method || got[1].Confidence != "" {
				t.Fatalf("expanded requests = %+v, want exact observed target %q", got, tc.want)
			}
		})
	}
}

func TestAPIRequestTemplateUsesObservedRouteAndSiblingRequestValues(t *testing.T) {
	c, err := New(DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	page, _ := url.Parse("https://app.example.test/items/item-01")
	c.rememberRouteContext(page)
	resource, _ := url.Parse("https://app.example.test/src/main.js")

	template := base.Request{
		Raw:        "https://api.example.test/api/EXPR/items/EXPR",
		Method:     "GET",
		Source:     "js-ast:goja",
		Evidence:   "request-call",
		Confidence: "template",
	}
	peer := base.Request{
		Raw:      "https://api.example.test/api/framework-react/catalog",
		Method:   "GET",
		Source:   "js-context:request",
		Evidence: "request-call",
	}
	got := c.expandDataContext([]base.Request{template, peer}, resource, "")
	want := "https://api.example.test/api/framework-react/items/item-01"
	if len(got) != 3 || got[2].Raw != want || got[2].Source != "js:observed-context" || got[2].Confidence != "" {
		t.Fatalf("expanded requests = %+v, want observed API route %q", got, want)
	}
}

func TestStoredAPIRequestTemplateResolvesAfterRouteIsObserved(t *testing.T) {
	c, err := New(DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	resource, _ := url.Parse("https://app.example.test/src/main.js")
	template := base.Request{
		Raw:        "https://api.example.test/api/EXPR/items/EXPR",
		Method:     "GET",
		Source:     "js-ast:goja",
		Evidence:   "request-call",
		Confidence: "template",
	}
	peer := base.Request{
		Raw:      "https://api.example.test/api/framework-react/catalog",
		Method:   "GET",
		Source:   "js-context:request",
		Evidence: "request-call",
	}
	c.rememberRouteRequestTemplates([]base.Request{template}, resource, "")
	c.rememberRouteRequestTemplates([]base.Request{peer}, resource, "")
	page, _ := url.Parse("https://app.example.test/items/item-01")
	c.rememberRouteContext(page)

	got := c.expandKnownRouteRequestTemplates()
	want := "https://api.example.test/api/framework-react/items/item-01"
	if len(got) != 1 || got[0].Raw != want || got[0].Method != "GET" {
		t.Fatalf("stored template resolved to %+v, want %q", got, want)
	}
}

func TestObservedResponseRequestBindsMultiSlotTemplateFromPublicEvidence(t *testing.T) {
	c, err := New(DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	resource, _ := url.Parse("http://app.example.test/src/views/detail.vue")
	template := base.Request{
		Raw:        "http://api.example.test/api/EXPR/items/EXPR",
		Method:     "GET",
		Source:     "js-ast:goja",
		Evidence:   "request-call",
		Confidence: "template",
	}
	c.rememberRouteRequestTemplates([]base.Request{template}, resource, "")
	page, _ := url.Parse("http://app.example.test/items/item-01")
	c.rememberRouteContext(page)
	responseURL, _ := url.Parse("http://api.example.test/api/framework-vue/catalog")

	got := c.rememberObservedRouteRequest(task{
		url:    responseURL,
		method: "GET",
		source: "js-context:request",
	}, &fetcher.Response{URL: responseURL, StatusCode: http.StatusOK})
	want := "http://api.example.test/api/framework-vue/items/item-01"
	if len(got) != 1 || got[0].Raw != want || got[0].Method != http.MethodGet {
		t.Fatalf("observed endpoint and route did not bind the public template: got=%+v want=%q", got, want)
	}
}

func TestFailedRequestDoesNotBindRouteTemplatePeer(t *testing.T) {
	c, err := New(DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	requestURL, _ := url.Parse("http://api.example.test/api/framework-vue/catalog")
	got := c.rememberObservedRouteRequest(task{url: requestURL, method: http.MethodGet, source: "js-context:request"}, &fetcher.Response{URL: requestURL, StatusCode: http.StatusNotFound})
	if len(got) != 0 || len(c.routeRequestPeers) != 0 {
		t.Fatalf("failed candidate incorrectly became route evidence: expanded=%+v peers=%+v", got, c.routeRequestPeers)
	}
}

func TestObservedSiblingRequestResolvesWriteInterfaceWithoutSending(t *testing.T) {
	c, err := New(DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	resource, _ := url.Parse("https://app.example.test/main.js")
	bodyParam := "query"
	template := base.Request{
		Raw:            "https://api.example.test/api/EXPR/search",
		Method:         "POST",
		Source:         "js-ast:goja",
		Evidence:       "request-call",
		Confidence:     "template",
		Headers:        map[string]string{"Content-Type": "application/json"},
		JSONBodyParams: []string{bodyParam},
	}
	peer := base.Request{
		Raw:      "https://api.example.test/api/framework-angular/catalog",
		Method:   "GET",
		Source:   "js-context:request",
		Evidence: "request-call",
	}
	got := c.expandDataContext([]base.Request{template, peer}, resource, "")
	want := "https://api.example.test/api/framework-angular/search"
	if len(got) != 3 || got[2].Raw != want || got[2].Method != "POST" || got[2].Confidence != "" {
		t.Fatalf("expanded requests = %+v, want exact POST interface %q", got, want)
	}
	if got[2].Headers["Content-Type"] != "application/json" || len(got[2].JSONBodyParams) != 1 || got[2].JSONBodyParams[0] != bodyParam {
		t.Fatalf("expanded request lost contract fields: %+v", got[2])
	}
}

func TestStoredWriteTemplateResolvesAfterRuntimePeerRequest(t *testing.T) {
	c, err := New(DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	resource, _ := url.Parse("https://app.example.test/main.js")
	template := base.Request{
		Raw:            "https://api.example.test/api/EXPR/search",
		Method:         "POST",
		Source:         "js-ast:goja",
		Evidence:       "request-call",
		Confidence:     "template",
		JSONBodyParams: []string{"query"},
	}
	c.rememberRouteRequestTemplates([]base.Request{template}, resource, "")
	peer := base.Request{
		Raw:      "https://api.example.test/api/framework-angular/catalog",
		Method:   "GET",
		Source:   "js-exec:request",
		Evidence: "executed-request-call",
	}
	c.rememberRouteRequestTemplates([]base.Request{peer}, resource, "")

	got := c.expandKnownRouteRequestTemplates()
	want := "https://api.example.test/api/framework-angular/search"
	if len(got) != 1 || got[0].Raw != want || got[0].Method != "POST" || len(got[0].JSONBodyParams) != 1 || got[0].JSONBodyParams[0] != "query" {
		t.Fatalf("stored write template resolved to %+v, want method and body contract at %q", got, want)
	}
}

func TestObservedSiblingRequestBindingRejectsAmbiguousValues(t *testing.T) {
	c, err := New(DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	resource, _ := url.Parse("https://app.example.test/main.js")
	template := base.Request{Raw: "https://api.example.test/api/EXPR/search", Method: "GET", Evidence: "request-call", Confidence: "template"}
	peers := []base.Request{
		{Raw: "https://api.example.test/api/site-a/catalog", Method: "GET", Source: "js-context:request", Evidence: "request-call"},
		{Raw: "https://api.example.test/api/site-b/catalog", Method: "GET", Source: "js-context:request", Evidence: "request-call"},
	}
	got := c.expandDataContext(append([]base.Request{template}, peers...), resource, "")
	if len(got) != 3 {
		t.Fatalf("ambiguous sibling values were expanded: %+v", got)
	}
}

func TestCDNRequestTemplateRequiresOwnedDocumentOrigin(t *testing.T) {
	for _, tc := range []struct {
		name, owner, target, method, evidence string
		pages                                 []string
		want                                  string
	}{
		{"owned document", "https://shop.test/view/", "https://shop.test/api/items/EXPR", "GET", "request-call", []string{"https://shop.test/view/items/public-31"}, "https://shop.test/api/items/public-31"},
		{"no document", "", "https://shop.test/api/items/EXPR", "GET", "request-call", []string{"https://shop.test/view/items/public-31"}, ""},
		{"other document", "https://other.test/view/", "https://shop.test/api/items/EXPR", "GET", "request-call", []string{"https://shop.test/view/items/public-31"}, ""},
		{"other API origin", "https://shop.test/view/", "https://api.test/api/items/EXPR", "GET", "request-call", []string{"https://shop.test/view/items/public-31"}, ""},
		{"foreign page", "https://shop.test/view/", "https://shop.test/api/items/EXPR", "GET", "request-call", []string{"https://other.test/view/items/public-31"}, ""},
		{"scheme mismatch", "https://shop.test/view/", "http://shop.test/api/items/EXPR", "GET", "request-call", []string{"https://shop.test/view/items/public-31"}, ""},
		{"port mismatch", "https://shop.test/view/", "https://shop.test:8443/api/items/EXPR", "GET", "request-call", []string{"https://shop.test/view/items/public-31"}, ""},
		{"ambiguous values", "https://shop.test/view/", "https://shop.test/api/items/EXPR", "GET", "request-call", []string{"https://shop.test/view/items/public-31", "https://shop.test/view/items/public-32"}, ""},
		{"anchor mismatch", "https://shop.test/view/", "https://shop.test/api/items/EXPR", "GET", "request-call", []string{"https://shop.test/view/users/public-31"}, ""},
		{"literal only", "https://shop.test/view/", "https://shop.test/api/items/EXPR", "GET", "literal", []string{"https://shop.test/view/items/public-31"}, ""},
		{"write method", "https://shop.test/view/", "https://shop.test/api/items/EXPR", "POST", "request-call", []string{"https://shop.test/view/items/public-31"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := New(DefaultOptions())
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			resource, _ := url.Parse("https://static.test/assets/detail.js")
			if tc.owner != "" {
				document, _ := url.Parse(tc.owner)
				c.moduleTasks = map[string]task{resource.String(): {url: resource, documentURL: document}}
			}
			for _, raw := range tc.pages {
				page, _ := url.Parse(raw)
				c.rememberRouteContext(page)
			}
			request := base.Request{Raw: tc.target, Method: tc.method, Evidence: tc.evidence, Confidence: "template"}
			got := c.expandDataContext([]base.Request{request}, resource, "")
			if tc.want == "" {
				if len(got) != 1 {
					t.Fatalf("unproven binding: %+v", got)
				}
			} else if len(got) != 2 || got[1].Raw != tc.want || got[1].Source != "js:route-context" {
				t.Fatalf("document-owned route not bound: got=%+v want=%s", got, tc.want)
			}
		})
	}
}

func TestCDNModuleRequestBindsFetchedPageValueEndToEnd(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	count := func(key string) {
		mu.Lock()
		hits[key]++
		mu.Unlock()
	}
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count("cdn " + r.Method + " " + r.URL.Path)
		if r.URL.Path != "/assets/detail.js" {
			t.Errorf("request escaped the owning document: %s", r.URL)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/javascript")
		fmt.Fprint(w, `const component={setup(){const id=window.location.pathname.split('/').at(-1);onMounted(()=>fetch(new URL('/api/items/'+id,window.location.origin)))}};export default component;`)
	}))
	defer cdn.Close()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count("page " + r.Method + " " + r.URL.Path)
		switch r.URL.Path {
		case "/", "/view/items/visible-17":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<html><a href="/view/items/visible-17">Item</a><script type="module" src="%s/assets/detail.js"></script></html>`, cdn.URL)
		case "/api/items/visible-17":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"visible-17"}`)
		default:
			t.Errorf("unproven page or API request: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer page.Close()
	opts := testNoProbeOptions()
	opts.Scope, opts.ScopeRegex = ScopeRegex, regexp.MustCompile("^("+regexp.QuoteMeta(page.URL)+"|"+regexp.QuoteMeta(cdn.URL)+")/")
	opts.Concurrency, opts.MaxDepth, opts.MaxURLs = 1, 3, 20
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.JSEngine = JSEngineGoja
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	results, err := c.Crawl(context.Background(), page.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, result := range results {
		found = found || result.URL == page.URL+"/api/items/visible-17" && result.Method == "GET" && result.StatusCode == 0 && result.Conditional
	}
	mu.Lock()
	defer mu.Unlock()
	if !found || hits["page GET /api/items/visible-17"] != 0 || len(hits) != 3 {
		t.Fatalf("missing document-bound clue or uninvoked callback sent a request: found=%v hits=%v", found, hits)
	}
}
