package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/winezer0/basecrawler/base"
)

func TestCandidateReportedBeforeFrontierAndWithoutDiscoverySink(t *testing.T) {
	opts := testNoProbeOptions()
	opts.RouteExec = false
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	seed, _ := url.Parse("https://example.test/")
	c.frontier.AddSeed(seed)
	requests := []base.Request{{Raw: "/items", Method: "GET", Source: "route:route-table", Kind: "route"}}
	c.toTasks(requests, seed, 1, seed.String())
	c.toTasks(requests, seed, 1, seed.String())
	if len(c.results) != 1 || c.results[0].URL != "https://example.test/items" || c.results[0].StatusCode != 0 || c.results[0].Confidence != "clue" {
		t.Fatalf("concrete route missing before any fetch, or repeated: %+v", c.results)
	}
	if c.discoveries != nil {
		t.Fatal("optional discovery ledger was allocated without a sink")
	}
}

func TestCandidateConversionPreservesOwnedContract(t *testing.T) {
	u, _ := url.Parse("https://example.test/api/search")
	body := `{"query":"blue"}`
	r := base.Request{Raw: u.String(), Method: "POST", Source: "form", Evidence: "request-call",
		Conditional: true, Attribute: "action", Tag: "form", Params: []string{"q"}, JSONBodyParams: []string{"query"},
		Headers: map[string]string{"X-Mode": "preview"}, RequestBody: &body, StaticRequestBody: &body,
		ParamValues: []base.ParamValue{{Name: "q", Values: []string{"blue"}, Kind: "select"}}}
	result := candidateResult(r, u, 2, "https://example.test/parent", "interface")
	r.Headers["X-Mode"], r.Params[0], r.JSONBodyParams[0], r.ParamValues[0].Values[0], body = "changed", "changed", "changed", "changed", "changed"
	if result.Method != "POST" || result.Source != "form" || result.Referer != "https://example.test/parent" || result.StatusCode != 0 ||
		!result.Conditional || result.Evidence != "request-call" || result.Attribute != "action" || result.Tag != "form" ||
		result.Headers["X-Mode"] != "preview" || *result.RequestBody != `{"query":"blue"}` || *result.StaticRequestBody != `{"query":"blue"}` ||
		!reflect.DeepEqual(result.Params, []string{"q"}) || !reflect.DeepEqual(result.JSONBodyParams, []string{"query"}) || result.ParamValues[0].Values[0] != "blue" {
		t.Fatalf("candidate contract lost or aliases input: %+v", result)
	}
}

func TestCandidateContractSurvivesReportingBranches(t *testing.T) {
	for name, request := range map[string]base.Request{
		"clue":        {Raw: "/api/items", Method: "POST", Source: "js-ast:goja", Confidence: "clue", Conditional: true},
		"template":    {Raw: "/api/items/EXPR", Method: "POST", Source: "js-ast:goja", Confidence: "template"},
		"interface":   {Raw: "/api/items", Method: "POST", Source: "form"},
		"route_shape": {Raw: "/items/:id", Method: "GET", Source: "route:route-table", Kind: "route"},
		"source_clue": {Raw: "/src/App.js", Source: "js-ast:goja", Evidence: "literal"},
		"get_form":    {Raw: "/search", Method: "GET", Source: "form"},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := New(testNoProbeOptions())
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			u, _ := url.Parse("https://example.test/")
			c.frontier.AddSeed(u)
			body := `{"query":"blue"}`
			request.Headers, request.RequestBody = map[string]string{"X-Mode": "preview"}, &body
			request.Params, request.JSONBodyParams = []string{"q"}, []string{"query"}
			c.toTasks([]base.Request{request}, u, 1, u.String())
			if len(c.results) == 0 {
				t.Fatal("candidate not reported")
			}
			for _, result := range c.results {
				if result.StatusCode != 0 || result.Headers["X-Mode"] != "preview" || result.RequestBody == nil || *result.RequestBody != body ||
					!reflect.DeepEqual(result.Params, request.Params) || !reflect.DeepEqual(result.JSONBodyParams, request.JSONBodyParams) || result.Conditional != request.Conditional {
					t.Fatalf("branch lost request evidence: %+v", result)
				}
			}
		})
	}
}

func TestCandidateReportingCapDoesNotHideResponse(t *testing.T) {
	opts := testNoProbeOptions()
	opts.MaxSeen = 1
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	first := Result{URL: "https://example.test/one", Method: "GET", Source: "a", Confidence: "clue"}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); c.emit(first) }()
	}
	wg.Wait()
	c.emit(Result{URL: "https://example.test/two", Method: "GET", Confidence: "clue"})
	c.emit(Result{URL: "https://example.test/two", Method: "GET", StatusCode: 405})
	c.emit(Result{URL: "https://example.test/three", Method: "GET", Error: "connection failed"})
	if len(c.results) != 3 || len(c.reportedCandidates) != 1 || c.results[1].StatusCode != 405 || c.results[2].Error == "" {
		t.Fatalf("dedup/cap suppressed response or failure: %+v", c.results)
	}
	c.finishCompletion(context.Background(), nil)
	if c.Completion().Complete || c.Completion().Status != "limited" {
		t.Fatalf("candidate overflow was hidden: %+v", c.Completion())
	}
}

func TestCandidateReportingKeepsParentsBeforeQueueDedup(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://example.test/")
	c.frontier.AddSeed(u)
	r := base.NewRequest("/shared", "a")
	c.toTasks([]base.Request{r, r}, u, 1, "https://example.test/first")
	c.toTasks([]base.Request{r}, u, 1, "https://example.test/second")
	if len(c.results) != 2 || c.results[0].Referer == c.results[1].Referer {
		t.Fatalf("parent evidence was merged or duplicated: %+v", c.results)
	}
}

func TestCandidateQualityAndScopeRemainSeparateFromDiscovery(t *testing.T) {
	opts := testNoProbeOptions()
	opts.Scope = ScopeSameHost
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://example.test/")
	c.frontier.AddSeed(u)
	for _, r := range []base.Request{
		{Raw: "/node_modules/helper.js", Method: "GET", Source: "js-ast:goja", Evidence: "literal"},
		{Raw: "/items/:id", Method: "GET", Source: "route:route-table", Kind: "route"},
		{Raw: "/api/conditional", Method: "GET", Source: "js-ast:goja", Evidence: "request-call", Conditional: true},
		{Raw: "https://outside.invalid/", Method: "GET", Source: "a"},
		{Raw: "/style.css?v=1", Method: "GET", Source: "link"},
		{Raw: "/unknown", Source: "js-ast:goja", Evidence: "literal"},
	} {
		c.reportConcreteCandidate(r, u, 1, u.String())
	}
	if len(c.results) != 0 {
		t.Fatalf("weak, excluded or unresolved targets were promoted: %+v", c.results)
	}
}

func TestCandidateSurvivesCancellationDuringReporting(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<a href="/next">next</a>`)
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.OnResult = func(r Result) {
		if r.URL == server.URL+"/next" && r.StatusCode == 0 {
			cancel()
		}
	}
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	results, _ := c.Crawl(ctx, server.URL)
	if hits.Load() != 1 || c.Completion().Status != "canceled" {
		t.Fatalf("cancel changed request behavior: hits=%d completion=%+v", hits.Load(), c.Completion())
	}
	for _, r := range results {
		if strings.HasSuffix(r.URL, "/next") && r.StatusCode == 0 && r.Confidence == "clue" {
			return
		}
	}
	t.Fatalf("cancellation discarded existing candidate: %+v", results)
}

func TestCandidateSurvivesDeadlineDuringReporting(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<a href="/next">next</a>`)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.OnResult = func(r Result) {
		if r.URL == server.URL+"/next" && r.StatusCode == 0 {
			<-ctx.Done()
		}
	}
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	results, _ := c.Crawl(ctx, server.URL)
	if hits.Load() != 1 || c.Completion().Status != "timed_out" {
		t.Fatalf("deadline changed request behavior: hits=%d completion=%+v", hits.Load(), c.Completion())
	}
	for _, r := range results {
		if r.URL == server.URL+"/next" && r.StatusCode == 0 && r.Confidence == "clue" {
			return
		}
	}
	t.Fatal("deadline discarded existing candidate")
}

func TestCandidateVisibleAfterRequestBudgetExhausted(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<a href="/next">next</a><script src="/app.js"></script><link rel="stylesheet" href="/style.css"><form method="POST" action="/submit"></form>`)
	}))
	defer server.Close()
	opts := testNoProbeOptions()
	opts.MaxURLs, opts.Concurrency = 1, 1
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.RouteExec = false
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	results, err := c.Crawl(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Fatalf("reporting consumed request budget: %d requests", hits.Load())
	}
	for _, path := range []string{"/next", "/app.js", "/submit"} {
		found := false
		for _, row := range results {
			if row.URL == server.URL+path {
				found = row.StatusCode == 0
			}
			if row.URL == server.URL+"/style.css" {
				t.Fatal("excluded CSS entered result output")
			}
		}
		if !found {
			t.Errorf("unrequested candidate missing: %s", path)
		}
	}
	foundPending := false
	for _, item := range c.Completion().Unvisited {
		if item.URL == server.URL+"/next" {
			foundPending = item.Reason == "url_limit"
		}
	}
	if !foundPending {
		t.Fatalf("missing request-budget reason: %+v", c.Completion())
	}
}

func TestExplicitSourceModuleSurvivesReportingNoiseFilter(t *testing.T) {
	opts := testNoProbeOptions()
	opts.NoiseFilter = true
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	seed, _ := url.Parse("https://example.test/")
	c.frontier.AddSeed(seed)
	c.toTasks([]base.Request{
		{Raw: "/node_modules/widget/Component.vue", Method: "GET", Source: "js-ast:goja", Kind: "chunk", Evidence: "module-load", Confidence: "certain"},
		{Raw: "/node_modules/widget/Example.vue", Source: "js-ast:goja", Evidence: "literal", Confidence: "certain"},
	}, seed, 1, seed.String())
	found := false
	for _, result := range c.results {
		if strings.HasSuffix(result.URL, "/Component.vue") {
			found = true
			if result.StatusCode != 0 || result.Evidence != "module-load" {
				t.Fatalf("invented response: %+v", result)
			}
		}
		if strings.HasSuffix(result.URL, "/Example.vue") && (result.Kind == "chunk" || result.Method != "" || result.StatusCode != 0) {
			t.Fatalf("noise literal promoted: %+v", result)
		}
	}
	if !found {
		t.Fatal("explicit source module was not reported")
	}
}
