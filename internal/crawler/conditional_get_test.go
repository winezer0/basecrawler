package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/winezer0/basecrawler/base"
)

func TestConditionalGETProbeFromPageJavaScript(t *testing.T) {
	for _, tc := range []struct {
		name     string
		override bool
		enabled  bool
	}{
		{"default", false, true},
		{"disabled", true, false},
		{"enabled", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			hits := map[string]int{}
			foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				hits["foreign"]++
				mu.Unlock()
				fmt.Fprint(w, `{}`)
			}))
			defer foreign.Close()
			source := fmt.Sprintf(`function View(input){if(input){
				fetch('/api/catalog');fetch('/api/catalog');fetch('/api/redirect');
				fetch('/api/over-quota');
				fetch('/api/unknown-options',unknownOptions);
				fetch('/api/unknown-method',{method:unknownMethod});
				fetch('/api/unknown-query?q='+unknownValue);
				fetch('/api/post',{method:'POST',body:'{}'});
				fetch('/logout');fetch('/api/delete');fetch(%q);
			}}`, foreign.URL+"/api/foreign")
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				hits[r.Method+" "+r.URL.Path]++
				mu.Unlock()
				switch r.URL.Path {
				case "/":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, `<html><body><script type="module" src="/app.js"></script></body></html>`)
				case "/app.js":
					w.Header().Set("Content-Type", "text/javascript")
					fmt.Fprint(w, source)
				case "/api/catalog":
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{"next":"/api/items/known"}`)
				case "/api/redirect":
					http.Redirect(w, r, "/logout", http.StatusFound)
				default:
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{}`)
				}
			}))
			defer server.Close()
			// Exercise production conditional defaults, disabling unrelated probes.
			opts := DefaultOptions()
			opts.FuzzPaths, opts.ProbeOpenAPI, opts.RouteExpand = false, false, false
			opts.FollowRobotsDisallow = false
			opts.Scope, opts.Concurrency, opts.MaxURLs = ScopeSameHost, 1, 30
			opts.MaxDepth, opts.MaxResourceDepth = 2, 8
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			opts.JSEngine = JSEngineGoja
			if tc.override {
				opts.ProbeConditionalGET = tc.enabled
			}
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			results, err := c.Crawl(context.Background(), server.URL+"/")
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]int{"GET /": 1, "GET /app.js": 1}
			if tc.enabled {
				want["GET /api/catalog"], want["GET /api/redirect"], want["GET /api/items/known"] = 1, 1, 1
			}
			mu.Lock()
			defer mu.Unlock()
			if len(hits) != len(want) {
				t.Fatalf("unproven request or missing positive control: hits=%v want=%v", hits, want)
			}
			for key, count := range want {
				if hits[key] != count {
					t.Fatalf("unexpected request count: hits=%v want=%v", hits, want)
				}
			}
			clue, probe := false, false
			for _, result := range results {
				if result.URL != server.URL+"/api/catalog" {
					continue
				}
				clue = clue || result.StatusCode == 0 && result.Confidence == "clue" && result.Conditional
				probe = probe || result.StatusCode == 200 && result.Source == conditionalGETProbeSource &&
					result.Evidence == conditionalGETProbeSource && result.Conditional
			}
			wantQuota := 0
			if tc.enabled {
				wantQuota = 2
			}
			if !clue || probe != tc.enabled || c.conditionalGETProbes != wantQuota {
				t.Fatalf("parser-to-probe provenance or quota incorrect: clue=%v probe=%v quota=%d", clue, probe, c.conditionalGETProbes)
			}
		})
	}
}

func TestConditionalGETProbeChain(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			var mu sync.Mutex
			counts := map[string]int{}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				counts[r.Method+" "+r.URL.Path]++
				mu.Unlock()
				if r.Method != "GET" {
					t.Errorf("unexpected write: %s", r.Method)
				}
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/api/catalog" {
					if r.Header.Get("X-View") != "known" {
						t.Error("request headers lost")
					}
					fmt.Fprint(w, `{"next":"/api/items/entry-b"}`)
				} else {
					fmt.Fprint(w, `{"id":"entry-b"}`)
				}
			}))
			defer srv.Close()
			opts := testNoProbeOptions()
			opts.Scope, opts.Concurrency, opts.MaxDepth = ScopeSameHost, 1, 4
			opts.ProbeConditionalGET = enabled
			var results []Result
			opts.OnResult = func(r Result) { results = append(results, r) }
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			u, _ := url.Parse(srv.URL + "/app.js")
			c.frontier.AddSeed(u)
			r := base.Request{Raw: "/api/catalog", Method: "GET", Source: "js-ast:goja", Evidence: "request-call", Conditional: true, Headers: map[string]string{"X-View": "known", "Accept": "application/*"}}
			tasks := c.toTasks([]base.Request{r, r}, u, 1, srv.URL+"/", true)
			for i := 0; i < 3 && len(tasks) > 0; i++ {
				tasks = c.runLevel(context.Background(), tasks)
			}
			if !enabled {
				if len(counts) != 0 || len(results) == 0 {
					t.Fatalf("disabled probes must retain clue without requests: hits=%v results=%+v", counts, results)
				}
				return
			}
			if counts["GET /api/catalog"] != 1 || counts["GET /api/items/entry-b"] != 1 || len(counts) != 2 {
				t.Fatalf("unexpected chain: %v", counts)
			}
			probe, next := false, false
			for _, result := range results {
				if result.URL == srv.URL+"/api/catalog" && result.StatusCode == 200 {
					probe = result.Source == conditionalGETProbeSource && result.Evidence == conditionalGETProbeSource && result.Conditional
				}
				next = next || result.URL == srv.URL+"/api/items/entry-b" && result.StatusCode == 200
			}
			if !probe || !next || c.conditionalGETProbes != 1 {
				t.Fatalf("probe provenance or discovery lost: %+v", results)
			}
			for _, peer := range c.routeRequestPeers {
				if peer.Raw == srv.URL+"/api/catalog" {
					t.Fatal("probe was promoted to browser request evidence")
				}
			}
		})
	}
}

func TestConditionalGETProbeRejectsUnprovenOrRiskyContracts(t *testing.T) {
	opts := testNoProbeOptions()
	opts.ProbeConditionalGET, opts.Scope = true, ScopeSameHost
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://app.test/main.js")
	c.frontier.AddSeed(u)
	seed := base.Request{Raw: "/api/records", Method: "GET", Source: "js-ast:goja", Evidence: "request-call", Confidence: "clue", Conditional: true}
	for _, tc := range []struct {
		name string
		edit func(*base.Request)
	}{
		{"POST", func(r *base.Request) { r.Method = "POST" }},
		{"method unknown", func(r *base.Request) { r.Method = "" }},
		{"not conditional", func(r *base.Request) { r.Conditional = false }},
		{"literal", func(r *base.Request) { r.Evidence = "literal" }},
		{"expression", func(r *base.Request) { r.Evidence = "expression" }},
		{"template", func(r *base.Request) { r.Raw = "/api/EXPR" }},
		{"encoded template", func(r *base.Request) { r.Raw = "/api/%257Bvalue%257D" }},
		{"route parameter", func(r *base.Request) { r.Raw = "/api/:id" }},
		{"unknown query", func(r *base.Request) { r.Kind = base.KindUnresolvedQuery }},
		{"missing query value", func(r *base.Request) { r.Params = []string{"q"} }},
		{"foreign", func(r *base.Request) { r.Raw = "https://other.test/api/records" }},
		{"credentials", func(r *base.Request) { r.Raw = "https://user:pass@app.test/api/records" }},
		{"fragment", func(r *base.Request) { r.Raw = "/api/records#unknown" }},
		{"body", func(r *base.Request) { body := "{}"; r.RequestBody = &body }},
		{"static body", func(r *base.Request) { body := "{}"; r.StaticRequestBody = &body }},
		{"body fields", func(r *base.Request) { r.JSONBodyParams = []string{"query"} }},
		{"unknown header", func(r *base.Request) { r.Headers = map[string]string{"X-Value": "EXPR"} }},
		{"logout", func(r *base.Request) { r.Raw = "/logout" }},
		{"destructive GET", func(r *base.Request) { r.Raw = "/api/delete" }},
		{"write-like GET", func(r *base.Request) { r.Raw = "/api/update?record=1" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := seed
			tc.edit(&r)
			if _, ok := c.conditionalGETProbe(r, u, 1, u.String()); ok {
				t.Fatalf("unexpected probe: %+v", r)
			}
		})
	}
	if c.conditionalGETProbes != 0 {
		t.Fatal("rejected candidates spent probe quota")
	}
	seed.Raw, seed.Params = "/api/records?q=blue", []string{"q"}
	if _, ok := c.conditionalGETProbe(seed, u, 1, u.String()); !ok {
		t.Fatal("explicit known query was rejected")
	}
}

func TestConditionalGETProbeBudgetAndRedirects(t *testing.T) {
	opts := testNoProbeOptions()
	opts.ProbeConditionalGET, opts.MaxConditionalGETProbes, opts.Scope = true, 1, ScopeSameHost
	var mu sync.Mutex
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.URL.Path)
		mu.Unlock()
		http.Redirect(w, r, "/logout", http.StatusFound)
	}))
	defer srv.Close()
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse(srv.URL + "/app.js")
	c.frontier.AddSeed(u)
	r := base.Request{Raw: "/api/records", Method: "GET", Evidence: "request-call", Confidence: "clue", Conditional: true}
	probe, ok := c.conditionalGETProbe(r, u, 1, u.String())
	if !ok {
		t.Fatal("first probe rejected")
	}
	r.Raw = "/api/other"
	if _, ok := c.conditionalGETProbe(r, u, 1, u.String()); ok {
		t.Fatal("probe quota exceeded")
	}
	tasks := c.runLevel(context.Background(), []task{probe})
	c.runLevel(context.Background(), tasks)
	if len(hits) != 1 || hits[0] != "/api/records" {
		t.Fatalf("unsafe redirect was fetched: %v", hits)
	}
}

func TestConditionalGETProbeRetainsResponseStatuses(t *testing.T) {
	for _, status := range []int{200, 401, 403, 404, 405} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
			}))
			defer srv.Close()
			opts := testNoProbeOptions()
			opts.ProbeConditionalGET, opts.Scope = true, ScopeSameHost
			var results []Result
			opts.OnResult = func(r Result) { results = append(results, r) }
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			u, _ := url.Parse(srv.URL + "/app.js")
			c.frontier.AddSeed(u)
			r := base.Request{Raw: "/api/records", Method: "GET", Evidence: "request-call", Confidence: "clue", Conditional: true}
			probe, ok := c.conditionalGETProbe(r, u, 1, u.String())
			if !ok {
				t.Fatal("probe rejected")
			}
			c.runLevel(context.Background(), []task{probe})
			if len(results) != 1 || results[0].StatusCode != status || results[0].Source != conditionalGETProbeSource || !results[0].Conditional {
				t.Fatalf("probe response lost or misclassified: %+v", results)
			}
		})
	}
}

func TestConditionalGETProbeReportsJSONLinkAtDepthBoundary(t *testing.T) {
	var itemHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/catalog" {
			itemHits++
			t.Errorf("depth limit bypassed: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"next":"/api/items/entry-b","unknown":"/api/EXPR","pattern":"/api/items/:id","template":"/api/{id}"}`)
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.ProbeConditionalGET, opts.Scope, opts.MaxDepth = true, ScopeSameHost, 1
	var results []Result
	opts.OnResult = func(r Result) { results = append(results, r) }
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse(srv.URL + "/app.js")
	c.frontier.AddSeed(u)
	r := base.Request{Raw: "/api/catalog", Method: "GET", Evidence: "request-call", Confidence: "clue", Conditional: true}
	probe, ok := c.conditionalGETProbe(r, u, 1, u.String())
	if !ok {
		t.Fatal("probe rejected")
	}
	tasks := c.runLevel(context.Background(), []task{probe})
	if len(tasks) != 0 || itemHits != 0 {
		t.Fatalf("depth not respected: tasks=%+v hits=%d", tasks, itemHits)
	}
	found := false
	for _, result := range results {
		if result.Source != "json" {
			continue
		}
		if result.URL != srv.URL+"/api/items/entry-b" || result.StatusCode != 0 || result.Confidence != "clue" {
			t.Fatalf("unproved JSON candidate emitted: %+v", result)
		}
		found = true
	}
	if !found {
		t.Fatalf("public response link lost at request depth limit: %+v", results)
	}
}

func TestConditionalGETProbeSourceMapRedirectGuard(t *testing.T) {
	var unsafeHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/logout" {
			unsafeHits++
			w.WriteHeader(200)
			return
		}
		http.Redirect(w, r, "/logout", http.StatusFound)
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.ProbeConditionalGET, opts.Scope = true, ScopeSameHost
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse(srv.URL + "/app.js.map")
	c.frontier.AddSeed(u)
	c.runLevel(context.Background(), []task{{url: u, method: "GET", source: "sourcemap", kind: "resource", conditionalProbeChain: true}})
	if unsafeHits != 0 {
		t.Fatalf("map redirect replaced probe safety policy: hits=%d", unsafeHits)
	}
}
