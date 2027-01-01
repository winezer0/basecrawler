package crawler

import (
	"context"
	"fmt"
	stdhtml "html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"golang.org/x/net/html"
)

func inlineFrame(body, attributes string) string {
	return `<iframe ` + attributes + ` srcdoc="` + stdhtml.EscapeString(body) + `"></iframe>`
}

func TestSrcdocDiscoveryAndDocumentBase(t *testing.T) {
	for _, engine := range []JSEngine{JSEngineGoja, JSEngineAuto} {
		t.Run(string(engine), func(t *testing.T) {
			var mu sync.Mutex
			var actual []string
			inner := `<base href="nested/"><a href="item">Nested</a>`
			child := `<base href="/widget/"><a href="detail">Detail</a><script src="/assets/frame.js"></script>` + inlineFrame(inner, "")
			page := `<base href="/parent/">` + inlineFrame(child, `src="/fallback"`)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				actual = append(actual, r.Method+" "+r.URL.RequestURI())
				mu.Unlock()
				switch r.URL.Path {
				case "/entry":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, page)
				case "/assets/frame.js":
					w.Header().Set("Content-Type", "text/javascript")
					fmt.Fprint(w, `fetch("api/catalog?limit=2");fetch(location.pathname+'/unknown');fetch(new URL('/origin-unknown',location.origin));`)
				default:
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{}`)
				}
			}))
			defer server.Close()
			opts := testNoProbeOptions()
			opts.JSEngine, opts.Concurrency, opts.MaxURLs, opts.MaxDepth = engine, 1, 15, 3
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			crawler, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer crawler.Close()
			if _, err := crawler.Crawl(context.Background(), server.URL+"/entry"); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			for _, want := range []string{"GET /widget/detail", "GET /widget/nested/item", "GET /assets/frame.js", "GET /widget/api/catalog?limit=2"} {
				found := false
				for _, got := range actual {
					found = found || got == want
				}
				if !found {
					t.Errorf("missing %s: %v", want, actual)
				}
			}
			for _, got := range actual {
				if strings.Contains(got, "/fallback") || strings.Contains(got, "/assets/api/") || strings.Contains(got, "/parent/api/") || strings.Contains(got, "unknown") {
					t.Errorf("wrong document context: %s", got)
				}
			}
		})
	}
}

func TestSrcdocSandboxInertAndLimits(t *testing.T) {
	cases := []struct {
		name, body string
		want       []string
		limited    bool
	}{
		{"literal", inlineFrame(`<a href="detail?a=1&amp;b=2">Detail</a>`, ""), []string{"https://example.test/portal/detail?a=1&b=2"}, false},
		{"empty overrides src", inlineFrame("", `src="/fallback"`), nil, false},
		{"template", `<template>` + inlineFrame(`<a href="/never">X</a>`, "") + `</template>`, nil, false},
		{"noscript", `<noscript>` + inlineFrame(`<a href="/never">X</a>`, "") + `</noscript>`, nil, false},
		{"sandbox", inlineFrame(`<script src="/blocked.js"></script><script>fetch('/blocked')</script><form action="/blocked-form"><button formaction="/blocked-button" hx-get="/blocked-hx">X</button></form><a href="detail">D</a>`, `sandbox`), []string{"https://example.test/portal/detail"}, false},
		{"inherited sandbox", inlineFrame(inlineFrame(`<script src="/blocked.js"></script><a href="detail">D</a>`, `sandbox="allow-scripts"`), `sandbox`), []string{"https://example.test/portal/detail"}, false},
		{"allowed scripts", inlineFrame(`<script src="frame.js"></script>`, `sandbox="allow-scripts"`), []string{"https://example.test/portal/frame.js"}, false},
		{"no unknown location", inlineFrame(`<script>fetch(location.pathname+'/unknown');fetch('/api/'+unknown)</script>`, ""), nil, false},
		{"byte budget", inlineFrame(strings.Repeat("x", srcdocMaxBytes+1)+`<a href="/never">X</a>`, ""), nil, true},
		{"document budget", strings.Repeat(inlineFrame("", ""), srcdocMaxDocuments+1), nil, true},
		{"node budget", inlineFrame(strings.Repeat(`<b></b>`, srcdocMaxNodes), ""), nil, true},
		{"nesting budget", nestedSrcdoc(srcdocMaxDepth + 1), nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := testNoProbeOptions()
			opts.JSEngine = JSEngineGoja
			opts.Scope = ScopeAny
			crawler, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer crawler.Close()
			doc, err := html.Parse(strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			baseURL, _ := url.Parse("https://example.test/portal/")
			tasks := crawler.srcdocTasks(doc, baseURL, baseURL.String(), task{})
			var got []string
			for _, task := range tasks {
				got = append(got, task.url.String())
			}
			sort.Strings(got)
			sort.Strings(tc.want)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("tasks = %v, want %v", got, tc.want)
			}
			if limited := crawler.completionReasons["srcdoc_parse_limit"] > 0; limited != tc.limited {
				t.Errorf("limited=%v, want %v", limited, tc.limited)
			}
		})
	}
}

func nestedSrcdoc(depth int) string {
	var body string
	for i := 0; i < depth; i++ {
		body = inlineFrame(body, "")
	}
	return body
}

func TestSrcdocRequestsRespectScopeMethodsAndBudget(t *testing.T) {
	for _, budget := range []int{2, 10} {
		t.Run(fmt.Sprint(budget), func(t *testing.T) {
			var mu sync.Mutex
			var received []string
			foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Errorf("foreign request sent: %s", r.URL) }))
			defer foreign.Close()
			child := fmt.Sprintf(`<a href="/detail">D</a><a href="%s/foreign">F</a><script>fetch('/post',{method:'POST',body:unknown});fetch('/api/'+unknown);</script>`, foreign.URL)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				received = append(received, r.Method+" "+r.URL.Path)
				mu.Unlock()
				if r.URL.Path == "/entry" {
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, inlineFrame(child, ""))
					return
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{}`)
			}))
			defer server.Close()
			opts := testNoProbeOptions()
			opts.MaxURLs, opts.Concurrency, opts.JSEngine = budget, 1, JSEngineGoja
			opts.Scope, opts.ScopeRegex = ScopeRegex, regexp.MustCompile("^"+regexp.QuoteMeta(server.URL)+"/")
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			crawler, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer crawler.Close()
			if _, err := crawler.Crawl(context.Background(), server.URL+"/entry"); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(received) > budget {
				t.Fatalf("budget exceeded: %v", received)
			}
			for _, request := range received {
				if request != "GET /entry" && request != "GET /detail" {
					t.Errorf("unproven request: %s", request)
				}
			}
			if len(received) != 2 {
				t.Errorf("expected entry and detail, got %v", received)
			}
		})
	}
}

func TestSrcdocConditionalGETUsesSharedProbePolicy(t *testing.T) {
	for _, external := range []bool{false, true} {
		for _, probes := range []bool{false, true} {
			t.Run(fmt.Sprintf("external=%v/probes=%v", external, probes), func(t *testing.T) {
				var mu sync.Mutex
				var requests []string
				foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					t.Errorf("out-of-scope probe: %s", r.URL)
				}))
				defer foreign.Close()
				script := fmt.Sprintf(`if(window.catalogEnabled){
				fetch('api/catalog?code=red',{headers:{Accept:'application/json'}});
				fetch('api/catalog?code=green',{headers:{Accept:'application/json'}});
				fetch('api/catalog?code=blue',{headers:{Accept:'application/json'}});
				fetch('api/catalog?code='+unknown);
				fetch('/post',{method:'POST',body:unknown});
				fetch('/logout');fetch(%q);
				}`, foreign.URL+"/foreign")
				child := "<script>" + script + "</script>"
				if external {
					child = `<script src="/assets/frame.js"></script>`
				}
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/entry" {
						w.Header().Set("Content-Type", "text/html")
						fmt.Fprint(w, inlineFrame(`<base href="/widget/">`+child, ""))
						return
					}
					if r.URL.Path == "/assets/frame.js" {
						w.Header().Set("Content-Type", "text/javascript")
						fmt.Fprint(w, script)
						return
					}
					mu.Lock()
					requests = append(requests, r.Method+" "+r.URL.RequestURI())
					mu.Unlock()
					if r.Method != "GET" || r.URL.Path != "/widget/api/catalog" || r.Header.Get("Accept") != "application/json" {
						t.Errorf("unproven or altered request: %s %s %v", r.Method, r.URL, r.Header)
					}
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{}`)
				}))
				defer server.Close()
				opts := testNoProbeOptions()
				opts.JSEngine, opts.ProbeConditionalGET, opts.Concurrency, opts.MaxURLs = JSEngineAuto, probes, 1, 15
				opts.Scope, opts.ScopeRegex = ScopeRegex, regexp.MustCompile("^"+regexp.QuoteMeta(server.URL)+"/")
				opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
				if opts.MaxConditionalGETProbes != 2 {
					t.Fatal("default probe budget changed")
				}
				crawler, err := New(opts)
				if err != nil {
					t.Fatal(err)
				}
				defer crawler.Close()
				results, err := crawler.Crawl(context.Background(), server.URL+"/entry")
				if err != nil {
					t.Fatal(err)
				}
				clues, observed := map[string]bool{}, map[string]bool{}
				for _, result := range results {
					if !strings.HasPrefix(result.URL, server.URL+"/widget/api/catalog?code=") || strings.Contains(result.URL, "EXPR") {
						continue
					}
					if result.Source == conditionalGETProbeSource {
						if result.StatusCode != 200 || !result.Conditional {
							t.Errorf("probe misclassified: %+v", result)
						}
						observed[result.URL] = true
					} else if result.StatusCode == 0 && result.Conditional && result.Confidence == "clue" {
						clues[result.URL] = true
					}
				}
				want := 0
				if probes {
					want = 2
				}
				mu.Lock()
				defer mu.Unlock()
				if len(clues) != 3 || len(observed) != want || len(requests) != want {
					t.Fatalf("clues=%v observed=%v requests=%v", clues, observed, requests)
				}
			})
		}
	}
}

func TestFunctionDeclarationRequestScheduling(t *testing.T) {
	apiCalls := `fetch('/api/records?code=red');fetch('/api/records?code=green');fetch('/api/records?code=blue');`
	for _, tc := range []struct {
		name, script string
		probes       bool
		want         int
	}{
		{"unused without probes", `function load(){` + apiCalls + `}`, false, 0},
		{"unused default probes", `function load(){` + apiCalls + `}`, true, 2},
		{"top level", apiCalls, false, 3},
		{"direct function", `function load(){` + apiCalls + `}load();`, false, 3},
		{"iife", `(function(){` + apiCalls + `})();`, false, 3},
		{"nested direct", `function start(){function load(){` + apiCalls + `}load();}start();`, false, 3},
		{"event untriggered", `document.addEventListener('click',()=>{` + apiCalls + `});`, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var calls []string
			program := tc.script + `function dormant(){fetch('/logout');fetch('/post',{method:'POST',body:unknown});fetch('/api/'+unknown);}`
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/entry" {
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, inlineFrame("<script>"+program+"</script>", ""))
					return
				}
				mu.Lock()
				calls = append(calls, r.Method+" "+r.URL.RequestURI())
				mu.Unlock()
				if r.Method != "GET" || r.URL.Path != "/api/records" {
					t.Errorf("unproven request: %s %s", r.Method, r.URL)
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{}`)
			}))
			defer server.Close()
			opts := testNoProbeOptions()
			opts.ProbeConditionalGET = tc.probes
			opts.Concurrency, opts.MaxURLs = 1, 15
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			crawler, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer crawler.Close()
			results, err := crawler.Crawl(context.Background(), server.URL+"/entry")
			if err != nil {
				t.Fatal(err)
			}
			found := map[string]bool{}
			for _, result := range results {
				if strings.HasPrefix(result.URL, server.URL+"/api/records?code=") {
					found[result.URL] = true
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if len(found) != 3 || len(calls) != tc.want {
				t.Fatalf("discoveries=%v actual=%v want actual=%d", found, calls, tc.want)
			}
		})
	}
}
