package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
)

func TestDOMEventGETDiscoveryPreservesProbeScopeAndBudget(t *testing.T) {
	for _, tc := range []struct {
		name   string
		probes bool
		engine JSEngine
		want   int
	}{
		{"default bounded probes", true, JSEngineGoja, 2},
		{"discovery without probing", false, JSEngineGoja, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var apiHits []string
			foreignHits := 0
			foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				foreignHits++
				mu.Unlock()
			}))
			defer foreign.Close()
			page := fmt.Sprintf(`<a class="filter" id="red">Red</a><a class="filter" id="green">Green</a><a class="filter" id="blue">Blue</a>
			<a class="foreign" id="outside">Outside</a><a class="missing">Missing</a>
			<script async src="/async.js"></script><script>$(document).ready(function(){
			$(".filter").click(function(e){var node=$(e.target);var code=node.attr("id");lookup(code);});
			function lookup(code){$.ajax({method:"GET",url:document.location.pathname,data:{ajax:true,code:code},headers:{Accept:"application/json"}});}
			$(".foreign").click(function(e){var code=$(this).attr("id");$.get(%q,{code:code});});
			$(".missing").click(function(e){var code=$(this).attr("id");$.get("/forbidden",{code:code});});
			});</script>`, foreign.URL+"/outside")
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" {
					t.Errorf("unexpected non-GET: %s", r.Method)
				}
				if r.URL.Path == "/async.js" {
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `var optionalTelemetry=true;`)
					return
				}
				if r.URL.Path == "/catalog" && r.URL.RawQuery == "" {
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, page)
					return
				}
				mu.Lock()
				apiHits = append(apiHits, r.URL.RequestURI())
				mu.Unlock()
				if r.URL.Path != "/catalog" || r.URL.Query().Get("ajax") != "true" || r.URL.Query().Get("code") == "" {
					t.Errorf("unproven request: %s", r.URL)
				}
				if r.Header.Get("Accept") != "application/json" {
					t.Error("request header contract was lost")
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{}`)
			}))
			defer server.Close()
			opts := testNoProbeOptions()
			opts.Scope, opts.ScopeRegex = ScopeRegex, regexp.MustCompile("^"+regexp.QuoteMeta(server.URL)+"/")
			opts.JSEngine, opts.ProbeConditionalGET = tc.engine, tc.probes
			opts.MaxConditionalGETProbes, opts.MaxURLs, opts.Concurrency = 2, 10, 1
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			results, err := c.Crawl(context.Background(), server.URL+"/catalog")
			if err != nil {
				t.Fatal(err)
			}
			clues, probes := map[string]bool{}, 0
			for _, result := range results {
				if result.Source == "js-ast:goja:dom-event" && strings.HasPrefix(result.URL, server.URL+"/catalog?") {
					if result.StatusCode != 0 || !result.Conditional || result.Confidence != "clue" {
						t.Fatalf("static clue promoted to observation: %+v", result)
					}
					clues[result.URL] = true
				}
				if result.Source == conditionalGETProbeSource && result.StatusCode == 200 {
					probes++
				}
			}
			wantClues := 3
			if tc.engine == JSEngineRegex {
				wantClues = 0
			}
			mu.Lock()
			defer mu.Unlock()
			if len(clues) != wantClues || len(apiHits) != tc.want || probes != tc.want || foreignHits != 0 {
				t.Fatalf("clues=%v API=%v probes=%d foreign=%d", clues, apiHits, probes, foreignHits)
			}
			if c.completionReasons["execution_async_script_order_unobserved"] != 1 {
				t.Fatal("async order boundary was suppressed")
			}
		})
	}
}
