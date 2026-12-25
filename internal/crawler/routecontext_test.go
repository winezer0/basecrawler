package crawler

import (
	"net/http"
	"net/url"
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
