package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/winezer0/basecrawler/fetcher"
)

func TestExecutionSourceLimitPreservesStaticRoutes(t *testing.T) {
	opts := testNoProbeOptions()
	opts.RouteExec = true
	opts.ExtractChunkGraph = true
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	routes := c.extractRouteGraph([]byte(esmExecBundle+strings.Repeat(" ", 2<<20)), "https://example.test/app.js")
	found := false
	for _, r := range routes {
		if r.Raw == "/static" {
			found = true
		}
	}
	if !found {
		t.Fatal("execution size limit discarded static routes")
	}
	c.finishCompletion(context.Background(), nil)
	got := c.Completion()
	if got.Status != "limited" || got.Complete {
		t.Fatalf("execution limit misclassified: %+v", got)
	}
	if len(got.Reasons) != 1 || got.Reasons[0].Code != "execution_source_limit" {
		t.Fatalf("unexpected reason: %+v", got.Reasons)
	}
}

func TestExecutionErrorRemainsAnalysisFailure(t *testing.T) {
	opts := testNoProbeOptions()
	opts.RouteExec = true
	opts.ExtractChunkGraph = true
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	brokenBundle := strings.Replace(esmExecBundle, "export const router =", "throw new Error('broken');\nexport const router =", 1)
	routes := c.extractRouteGraph([]byte(brokenBundle), "https://example.test/broken.js")
	staticRouteFound := false
	execRoutes := map[string]bool{}
	for _, route := range routes {
		staticRouteFound = staticRouteFound || route.Raw == "/static"
		if strings.Contains(route.Source, "exec") {
			execRoutes[route.Raw] = true
		}
	}
	if !staticRouteFound {
		t.Fatalf("runtime exception discarded statically parsed routes: %+v", routes)
	}
	for _, want := range []string{"/billing", "/audit", "/settings"} {
		if !execRoutes[want] {
			t.Errorf("runtime exception discarded partial execution route %s: %+v", want, routes)
		}
	}
	c.finishCompletion(context.Background(), nil)
	got := c.Completion()
	if got.Status != "partial_failure" || len(got.Reasons) != 1 || got.Reasons[0].Code != "analysis_failure" {
		t.Fatalf("actual execution failure hidden: %+v", got)
	}
}

func TestReplayContinuesAfterOneModuleExecutionError(t *testing.T) {
	opts := testNoProbeOptions()
	opts.RouteExec = true
	opts.ExtractChunkGraph = true
	opts.MaxDepth = 3
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	badURL, _ := url.Parse("https://example.test/a-broken.js")
	goodURL, _ := url.Parse("https://example.test/z-good.js")
	c.frontier.AddSeed(badURL)
	c.moduleBodies = map[string][]byte{
		badURL.String():  []byte("throw new Error('broken');\n" + esmExecBundle),
		goodURL.String(): []byte(strings.ReplaceAll(esmExecBundle, "/static", "/still-ok")),
	}
	c.moduleTasks = map[string]task{
		badURL.String():  {url: badURL, depth: 0},
		goodURL.String(): {url: goodURL, depth: 0},
	}

	pending := c.replayObservedModules(context.Background())
	foundGoodRoute := false
	for _, item := range pending {
		if item.url != nil && item.url.Path == "/still-ok" {
			foundGoodRoute = true
		}
	}
	if !foundGoodRoute {
		t.Fatalf("later module route was lost after an earlier execution error: %+v", pending)
	}
	c.finishCompletion(context.Background(), nil)
	completion := c.Completion()
	if completion.Status != "partial_failure" || len(completion.Reasons) != 1 || completion.Reasons[0].Code != "analysis_failure" {
		t.Fatalf("module execution error should remain visible: %+v", completion)
	}
}

func TestSvelteDataRequestsAreScheduled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/__data.json") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{}`)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<script>__sveltekit_example={};kit.start(app,element,{node_ids:[0,2],data:[{type:"data",data:{},uses:{}},{type:"data",data:{},uses:{}}]});</script>`)
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.MaxDepth = 1
	opts.MaxURLs = 10
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	results, err := c.Crawl(context.Background(), srv.URL+"/docs?show=input")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if strings.Contains(r.URL, "/docs/__data.json?") && strings.Contains(r.URL, "show=input") && r.StatusCode == 200 {
			return
		}
	}
	t.Fatalf("hydration candidates were not requested: %+v", results)
}

func TestTraversalCompletion(t *testing.T) {
	for _, tc := range []struct {
		name   string
		quota  int
		status string
	}{{"normal", 0, "complete"}, {"quota", 1, "limited"}, {"failure", 0, "limited"}} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				if tc.name == "failure" {
					w.WriteHeader(503)
					return
				}
				if r.URL.Path == "/" {
					fmt.Fprint(w, `<a href="/child">child</a>`)
				}
			}))
			defer srv.Close()
			opts := testNoProbeOptions()
			opts.MaxDepth = 3
			opts.MaxURLs = tc.quota
			opts.Concurrency = 1
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if c.Completion().Complete {
				t.Fatal("unstarted crawler marked complete")
			}
			_, _ = c.Crawl(context.Background(), srv.URL)
			got := c.Completion()
			if got.Status != tc.status {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestFilteredCSSKeepsCompletionAccurate(t *testing.T) {
	for _, tc := range []struct {
		name             string
		reasons          map[string]int
		wantComplete     bool
	}{
		{
			name:         "filtered CSS is an intentional terminal filter",
			reasons:      map[string]int{"request_filtered_css_suffix": 1},
			wantComplete: true,
		},
		{
			name: "filtered CSS does not hide a real resource boundary",
			reasons: map[string]int{
				"request_filtered_css_suffix": 1,
				"resource_depth_limit":       1,
			},
			wantComplete: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := New(testNoProbeOptions())
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			for code, count := range tc.reasons {
				c.noteCompletion(code, count)
			}
			c.finishCompletion(context.Background(), nil)

			got := c.Completion()
			if got.Complete != tc.wantComplete {
				t.Fatalf("complete = %t, want %t; reasons = %+v", got.Complete, tc.wantComplete, got.Reasons)
			}
			if got.Status != "limited" {
				t.Fatalf("status = %q, want limited; reasons = %+v", got.Status, got.Reasons)
			}
		})
	}
}

func TestHTTP5xxResponseIsRecordedAfterRetries(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/broken" {
			http.NotFound(w, r)
			return
		}
		attempts.Add(1)
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = fmt.Fprint(w, "upstream failed")
	}))
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.Concurrency = 1
	opts.Retries = 2
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	results, err := c.Crawl(context.Background(), srv.URL+"/broken")
	if err != nil {
		t.Fatal(err)
	}
	if got := attempts.Load(); got != 3 {
		t.Fatalf("request attempts = %d, want 3", got)
	}
	found := false
	for _, result := range results {
		if result.URL == srv.URL+"/broken" {
			found = true
			if result.StatusCode != http.StatusServiceUnavailable {
				t.Fatalf("recorded status = %d, want 503", result.StatusCode)
			}
			if result.Error == "" {
				t.Fatal("recorded 500 response should retain its retry failure")
			}
		}
	}
	if !found {
		t.Fatalf("failed HTTP response missing from crawler results: %+v", results)
	}
	completion := c.Completion()
	if completion.Status != "limited" || !completion.Complete {
		t.Fatalf("HTTP status response should be a completed attempt with a warning: %+v", completion)
	}
	if len(completion.Reasons) != 1 || completion.Reasons[0].Code != "http_status_error" || completion.Reasons[0].Count != 1 {
		t.Fatalf("5xx status should remain visible in completion: %+v", completion)
	}
	if completion.RequestsAttempted != 1 || completion.WireRequests != 3 || completion.RetryAttempts != 2 {
		t.Fatalf("logical/wire/retry metrics = %+v", completion)
	}
	queuedURL, err := url.Parse(srv.URL + "/queued")
	if err != nil {
		t.Fatal(err)
	}
	c.trackPending([]task{{url: queuedURL}})
	if completion := c.Completion(); completion.Complete {
		t.Fatalf("HTTP warning must not hide queued work: %+v", completion)
	}
}

func TestCompletionTracksRequestedAndFinalURLsAndPerURLStopReason(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprint(w, `<a href="/child">child</a>`)
	}))
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.Concurrency = 1
	opts.MaxURLs = 1
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	results, err := c.Crawl(context.Background(), srv.URL+"/start")
	if err != nil {
		t.Fatal(err)
	}
	var foundAlias bool
	for _, result := range results {
		if result.RequestedURL == srv.URL+"/start" {
			foundAlias = true
			if result.URL != srv.URL+"/final" || result.StatusCode != http.StatusOK {
				t.Fatalf("redirect result = %+v", result)
			}
		}
	}
	if !foundAlias {
		t.Fatalf("requested/final URL mapping missing from results: %+v", results)
	}

	completion := c.Completion()
	if len(completion.Requests) != 1 {
		t.Fatalf("request attempts = %+v, want the seed request only", completion.Requests)
	}
	attempt := completion.Requests[0]
	if attempt.Sequence != 1 || attempt.RequestedURL != srv.URL+"/start" || attempt.FinalURL != srv.URL+"/final" || attempt.Method != "GET" || attempt.State != "complete" {
		t.Fatalf("request trace = %+v", attempt)
	}
	if attempt.StatusCode != http.StatusOK {
		t.Fatalf("request trace status = %d, want 200", attempt.StatusCode)
	}
	for _, pending := range completion.Unvisited {
		if pending.URL == srv.URL+"/child" {
			if pending.Reason != "url_limit" {
				t.Fatalf("child pending reason = %q, want url_limit", pending.Reason)
			}
			return
		}
	}
	t.Fatalf("limited child URL missing from completion: %+v", completion.Unvisited)
}

func TestCompletionRecordsExplicitRequestMethod(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	u, err := url.Parse("https://example.test/api")
	if err != nil {
		t.Fatal(err)
	}
	c.beginRequest(task{url: u, method: "post"})
	got := c.requestAttempts[requestIdentity("POST", u.String())]
	if got.Method != "POST" {
		t.Fatalf("request method = %q, want POST", got.Method)
	}
}

func TestCompletionRetainsMethodForPendingTargetsAndDoesNotGuessReasons(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	u, err := url.Parse("https://example.test/api/action")
	if err != nil {
		t.Fatal(err)
	}
	c.trackPending([]task{{url: u, method: "POST", source: "form"}})
	c.noteCompletion("host_page_limit", 1)
	c.finishCompletion(context.Background(), nil)

	completion := c.Completion()
	if len(completion.Unvisited) != 1 {
		t.Fatalf("pending targets = %+v, want one", completion.Unvisited)
	}
	pending := completion.Unvisited[0]
	if pending.Method != "POST" || pending.Reason != "not_dispatched" {
		t.Fatalf("pending method/reason = %q/%q, want POST/not_dispatched", pending.Method, pending.Reason)
	}
}

func TestCompletionSeparatesPendingMethodsAndCapturesResponseEvidence(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	u, err := url.Parse("https://example.test/flight?_rsc=abc")
	if err != nil {
		t.Fatal(err)
	}
	c.trackPending([]task{
		{url: u, method: "GET", source: "next-rsc:segment"},
		{url: u, method: "POST", source: "form"},
	})
	task := task{url: u, method: "POST", source: "form", headers: map[string]string{
		"RSC": "1", "Next-Router-State-Tree": "root", "Authorization": "private",
	}}
	c.beginRequest(task)
	c.finishRequest(task, &fetcher.Response{
		URL: u, StatusCode: http.StatusOK, ContentType: "text/x-component", Truncated: true,
	}, nil)
	c.finishCompletion(context.Background(), nil)

	completion := c.Completion()
	if len(completion.Requests) != 1 || completion.Requests[0].Method != "POST" {
		t.Fatalf("request evidence = %+v, want one POST attempt", completion.Requests)
	}
	attempt := completion.Requests[0]
	if attempt.ContentType != "text/x-component" || !attempt.Truncated {
		t.Fatalf("response evidence = %+v, want content type and truncation", attempt)
	}
	if attempt.ProtocolHeaders["rsc"] != "1" || attempt.ProtocolHeaders["next-router-state-tree"] != "root" {
		t.Fatalf("protocol headers = %+v", attempt.ProtocolHeaders)
	}
	if _, leaked := attempt.ProtocolHeaders["authorization"]; leaked {
		t.Fatalf("non-protocol header leaked into completion evidence: %+v", attempt.ProtocolHeaders)
	}
	if len(completion.Unvisited) != 1 || completion.Unvisited[0].Method != "GET" {
		t.Fatalf("other method should remain pending: %+v", completion.Unvisited)
	}
}

func TestCompletionMarksHostPageLimitOnAffectedURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/" {
			_, _ = fmt.Fprint(w, `<a href="/child">child</a>`)
		}
	}))
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.Concurrency = 1
	opts.MaxURLs = 10
	opts.MaxPagesPerHost = 1
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Crawl(context.Background(), srv.URL); err != nil {
		t.Fatal(err)
	}
	for _, pending := range c.Completion().Unvisited {
		if pending.URL == srv.URL+"/child" {
			if pending.Reason != "host_page_limit" {
				t.Fatalf("child pending reason = %q, want host_page_limit", pending.Reason)
			}
			return
		}
	}
	t.Fatalf("host-limited child URL missing from completion: %+v", c.Completion().Unvisited)
}

func TestApplicationDataRequestsDoNotConsumeHostPageCap(t *testing.T) {
	cases := []struct {
		name   string
		source string
		kind   string
	}{
		{name: "next-data", source: "next-data:route"},
		{name: "svelte-data", source: "svelte-data:page"},
		{name: "rsc", source: "next-rsc:segment", kind: "rsc"},
		{name: "finite-enum-js-get", source: "js-context:enum-request"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{}`)
			}))
			defer srv.Close()

			opts := testNoProbeOptions()
			opts.MaxPagesPerHost = 1
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()

			u, err := url.Parse(srv.URL + "/data")
			if err != nil {
				t.Fatal(err)
			}
			c.mu.Lock()
			c.pagesPerHost[u.Host] = opts.MaxPagesPerHost
			c.mu.Unlock()

			c.processOne(context.Background(), task{url: u, method: "GET", source: tc.source, kind: tc.kind, depth: 1})
			if hits.Load() != 1 {
				t.Fatalf("application data request was blocked by the HTML page cap: hits=%d completion=%+v", hits.Load(), c.Completion())
			}
			c.mu.Lock()
			used := c.pagesPerHost[u.Host]
			c.mu.Unlock()
			if used != opts.MaxPagesPerHost {
				t.Fatalf("application data request changed HTML page usage: got %d, want %d", used, opts.MaxPagesPerHost)
			}
		})
	}
}

func TestTransportFailureEmitsPerURLErrorResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, ok := w.(http.Hijacker)
		if !ok {
			t.Error("test server does not support hijacking")
			return
		}
		conn, _, err := h.Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		_ = conn.Close()
	}))
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.Concurrency = 1
	opts.Retries = 0
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	results, err := c.Crawl(context.Background(), srv.URL+"/disconnect")
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range results {
		if result.URL == srv.URL+"/disconnect" {
			if result.StatusCode != 0 || result.Error == "" {
				t.Fatalf("transport failure row = %+v", result)
			}
			return
		}
	}
	t.Fatalf("transport failure missing from per-URL results: %+v", results)
}

func TestBootstrapFailureEmitsPerURLErrorResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprint(w, "<html><body>ok</body></html>")
	}))
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.Concurrency = 1
	opts.Retries = 0
	opts.FollowRobots = true
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	results, err := c.Crawl(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range results {
		if result.URL == srv.URL+"/robots.txt" {
			if result.StatusCode != http.StatusInternalServerError || result.Error == "" {
				t.Fatalf("bootstrap failure row = %+v", result)
			}
			return
		}
	}
	t.Fatalf("robots failure missing from per-URL results: %+v", results)
}

func TestCompletionTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer srv.Close()
	opts := testNoProbeOptions()
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, _ = c.Crawl(ctx, srv.URL)
	if got := c.Completion(); got.Status != "timed_out" || got.Complete {
		t.Fatalf("timeout hidden: %+v", got)
	}
}

func TestObservedJSGETRequestBypassesHostPageLimit(t *testing.T) {
	var apiHits, pageHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/runtime-config" {
			apiHits.Add(1)
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		pageHits.Add(1)
		_, _ = w.Write([]byte(`<html><body>page</body></html>`))
	}))
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.MaxPagesPerHost = 1
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	apiURL, err := url.Parse(srv.URL + "/api/runtime-config")
	if err != nil {
		t.Fatal(err)
	}
	c.pagesPerHost[apiURL.Host] = 1
	apiCall := task{url: apiURL, method: "GET", source: "js-ast:goja", evidence: "request-call"}
	c.processOne(context.Background(), apiCall)

	pageURL, err := url.Parse(srv.URL + "/next-page")
	if err != nil {
		t.Fatal(err)
	}
	c.processOne(context.Background(), task{url: pageURL, source: "a"})
	if apiHits.Load() != 1 || pageHits.Load() != 0 {
		t.Fatalf("observed API calls should bypass the page cap while navigation stays capped: api=%d page=%d", apiHits.Load(), pageHits.Load())
	}
}
