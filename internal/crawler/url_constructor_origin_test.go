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

	"github.com/winezer0/basecrawler/base"
)

func TestURLConstructorsUseDocumentOriginAcrossScriptHosts(t *testing.T) {
	for _, html := range []bool{false, true} {
		for _, probe := range []bool{false, true} {
			t.Run(fmt.Sprintf("html=%t/probe=%t", html, probe), func(t *testing.T) {
				var mu sync.Mutex
				hits := map[string]int{}
				source := `const target=new URL('/api/items?q=blue',location.origin);target.searchParams.set('page',2);fetch(target,{headers:{'X-Proof':'declared'}});
fetch(new URL('/api/inline',window.location.origin));
fetch(new URL('/api/post',location.origin),{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({query:'blue'})});
const unbound=new URL('/api/unbound',unknownOrigin);fetch(unbound);
const changed=new URL('/api/stale',location.origin);changed.href=unknown;fetch(changed);
const unused=new URL('/api/unused',location.origin);console.log(unused);
function shadow(location){const hidden=new URL('/api/shadow',location.origin);fetch(hidden);}`
				serve := func(role string, w http.ResponseWriter, r *http.Request) {
					mu.Lock()
					hits[role+" "+r.Method+" "+r.URL.Path]++
					mu.Unlock()
					if r.URL.Path == "/assets/entry.js" {
						w.Header().Set("Content-Type", "text/javascript")
						fmt.Fprint(w, source)
					} else {
						if r.URL.Path == "/api/items" && (r.URL.RawQuery != "q=blue&page=2" || r.Header.Get("X-Proof") != "declared") {
							t.Errorf("query/header contract changed: %s %v", r.URL, r.Header)
						}
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(401)
						fmt.Fprint(w, `{}`)
					}
				}
				cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serve("cdn", w, r) }))
				defer cdn.Close()
				page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/view/" {
						serve("page", w, r)
						return
					}
					mu.Lock()
					hits["page GET /view/"]++
					mu.Unlock()
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprintf(w, `<html><base href="%s/base/"><script src="%s/assets/entry.js"></script></html>`, cdn.URL, cdn.URL)
				}))
				defer page.Close()
				opts := testNoProbeOptions()
				opts.Scope, opts.ScopeRegex = ScopeRegex, regexp.MustCompile("^("+regexp.QuoteMeta(page.URL)+"|"+regexp.QuoteMeta(cdn.URL)+")/")
				opts.Concurrency, opts.MaxDepth, opts.MaxURLs = 1, 3, 30
				opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
				opts.JSEngine, opts.RouteExec, opts.ProbeConditionalGET = JSEngineGoja, false, probe
				c, err := New(opts)
				if err != nil {
					t.Fatal(err)
				}
				defer c.Close()
				entry, origin, role := cdn.URL+"/assets/entry.js", cdn.URL, "cdn"
				if html {
					entry, origin, role = page.URL+"/view/", page.URL, "page"
				}
				results, err := c.Crawl(context.Background(), entry)
				if err != nil {
					t.Fatal(err)
				}
				mu.Lock()
				defer mu.Unlock()
				want := map[string]int{"cdn GET /assets/entry.js": 1, role + " GET /api/items": 1, role + " GET /api/inline": 1}
				if html {
					want["page GET /view/"] = 1
				}
				if len(want) != len(hits) {
					t.Fatalf("wrong origin or unproven request: got=%v want=%v", hits, want)
				}
				for key, count := range want {
					if hits[key] != count {
						t.Fatalf("hits=%v want=%v", hits, want)
					}
				}
				item, post, clue := false, false, false
				for _, r := range results {
					item = item || r.URL == origin+"/api/items?q=blue&page=2" && r.StatusCode == 401
					if r.URL == origin+"/api/post" {
						post = r.Method == "POST" && r.StatusCode == 0 && r.RequestBody == nil && r.StaticRequestBody != nil && *r.StaticRequestBody == `{"query":"blue"}`
					}
					if strings.HasSuffix(r.URL, "/api/unbound") {
						clue = r.Confidence == "clue" && r.Kind == base.KindUnresolvedOrigin && r.StatusCode == 0
					}
				}
				if !item || !post || !clue {
					t.Fatalf("lost evidence: item=%t post=%t clue=%t", item, post, clue)
				}
			})
		}
	}
}
