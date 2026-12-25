package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/winezer0/basecrawler/base"
)

func TestFollowConditionalNavigation(t *testing.T) {
	u, _ := url.Parse("https://example.test/app/main.js")
	seed := base.Request{Raw: "/reports/", Method: "GET", Kind: "route", Source: "js-ast:goja", Evidence: "navigation-call", Confidence: "clue", Conditional: true}
	for _, tc := range []struct {
		name string
		raw  string
		want bool
	}{
		{"root-path", "/reports/", true}, {"absolute", "https://example.test/reports/", true},
		{"foreign", "https://foreign.test/reports/", false}, {"port", "https://example.test:9443/reports/", false},
		{"downgrade", "http://example.test/reports/", false}, {"network-path", "//example.test/reports/", false},
		{"relative", "reports/", false}, {"dynamic", "/reports/EXPR", false},
		{"parameter", "/reports/:id", false}, {"query", "/reports/?q=blue", false},
		{"empty-query", "/reports/?", false}, {"fragment", "/#/reports/", false},
		{"credentials", "https://user@example.test/reports/", false}, {"backslash", "/reports\\other/", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := seed
			r.Raw = tc.raw
			if got := followConditionalNavigation(r, u); got != tc.want {
				t.Fatalf("follow %q = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
	for _, edit := range []func(*base.Request){
		func(r *base.Request) { r.Method = "POST" }, func(r *base.Request) { r.Evidence = "request-call" },
		func(r *base.Request) { r.Evidence = "literal" }, func(r *base.Request) { r.Source = "comment" },
		func(r *base.Request) { r.Headers = map[string]string{"X-Key": "value"} },
		func(r *base.Request) { body := "{}"; r.RequestBody = &body },
	} {
		r := seed
		edit(&r)
		if followConditionalNavigation(r, u) {
			t.Fatalf("unexpected admission: %+v", r)
		}
	}
}

func TestConditionalNavigationSubApplication(t *testing.T) {
	for _, tc := range []struct {
		name                              string
		budget, depth                     int
		wantEntry, wantScript, wantDetail bool
	}{
		{"complete", 12, 2, true, true, true},
		{"budget", 2, 2, false, false, false},
		{"depth", 12, 1, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			counts := map[string]int{}
			var results []Result
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				counts[r.URL.Path]++
				mu.Unlock()
				switch r.URL.Path {
				case "/":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, `<script src="/app.js"></script>`)
				case "/app.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `window.open((()=>location.origin+"/reports/")(),"_blank");window.open((()=>"https://foreign.invalid/reports/")());fetch("/api/"+unknown);`)
				case "/reports/":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, `<a href="./detail">detail</a><script type="module" src="./assets/main.js"></script><link rel="stylesheet" href="./assets/main.css">`)
				case "/reports/detail":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, `<title>Detail</title>`)
				case "/reports/assets/main.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `fetch("/api/reports",{method:"POST",body:unknown});`)
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			opts.RouteExec = false // Exercise static evidence without executing UI handlers.
			opts.Scope, opts.Concurrency, opts.MaxURLs, opts.MaxDepth = ScopeSameHost, 1, tc.budget, tc.depth
			opts.OnResult = func(r Result) { results = append(results, r) }
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := c.Crawl(ctx, srv.URL+"/"); err != nil {
				t.Fatal(err)
			}
			if (counts["/reports/"] > 0) != tc.wantEntry || (counts["/reports/assets/main.js"] > 0) != tc.wantScript || (counts["/reports/detail"] > 0) != tc.wantDetail {
				t.Fatalf("unexpected traversal: %v", counts)
			}
			if sum := counts["/"] + counts["/app.js"] + counts["/reports/"] + counts["/reports/assets/main.js"] + counts["/reports/detail"]; sum > tc.budget {
				t.Fatalf("budget exceeded: %v", counts)
			}
			if tc.wantEntry {
				found := false
				for _, r := range results {
					if r.URL == srv.URL+"/reports/" && r.StatusCode == 200 {
						found = true
						if !r.Conditional || r.Evidence != "navigation-call" {
							t.Fatalf("lost evidence: %+v", r)
						}
					}
				}
				if !found {
					t.Fatal("missing navigation response")
				}
			}
		})
	}
}
