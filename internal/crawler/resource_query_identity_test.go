package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Exercise extraction, frontier admission, wire requests, and both output streams.
// An accessible queryless resource is not evidence that its URL was referenced.
func TestCrawlerPreservesExplicitResourceQueryIdentity(t *testing.T) {
	for _, engine := range []JSEngine{JSEngineRegex, JSEngineGoja, JSEngineAuto} {
		for _, input := range []struct {
			name  string
			html  bool
			plain bool
		}{
			{name: "module_query_only"},
			{name: "module_both_explicit", plain: true},
			{name: "html_query_only", html: true},
			{name: "html_both_explicit", html: true, plain: true},
		} {
			t.Run(string(engine)+"/"+input.name, func(t *testing.T) {
				const versioned = "/assets/shared.js?v=build123&mode=module"
				const plain = "/assets/shared.js"
				var mu sync.Mutex
				wire := map[string]int{}
				var discoveries []Result
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					mu.Lock()
					wire[r.Method+" "+r.URL.RequestURI()]++
					mu.Unlock()
					switch r.URL.Path {
					case "/":
						w.Header().Set("Content-Type", "text/html")
						if input.html {
							fmt.Fprint(w, `<script src="/assets/shared.js?v=build123&amp;mode=module"></script>`)
							if input.plain {
								fmt.Fprint(w, `<script src="/assets/shared.js"></script>`)
							}
						} else {
							fmt.Fprint(w, `<script type="module" src="/entry.js"></script>`)
						}
					case "/entry.js":
						w.Header().Set("Content-Type", "application/javascript")
						fmt.Fprintf(w, "import %q;\n", versioned)
						if input.plain {
							fmt.Fprintf(w, "export * from %q;\n", plain)
						}
					case plain:
						// Both spellings really exist and return different representations.
						w.Header().Set("Content-Type", "application/javascript")
						if input.html {
							fmt.Fprintf(w, "void %q;", r.URL.RawQuery)
						} else {
							fmt.Fprintf(w, "export const identity = %q;", r.URL.RawQuery)
						}
					default:
						http.NotFound(w, r)
					}
				}))
				defer server.Close()

				opts := testNoProbeOptions()
				opts.JSEngine = engine
				opts.Concurrency, opts.PerHostConcurrency = 1, 1
				opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
				opts.Scope = ScopeSameHost
				opts.MaxDepth, opts.MaxURLs, opts.MaxSeen = 2, 32, 128
				opts.OnDiscovery = func(r Result) {
					mu.Lock()
					discoveries = append(discoveries, r)
					mu.Unlock()
				}
				crawler, err := New(opts)
				if err != nil {
					t.Fatal(err)
				}
				defer crawler.Close()
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				results, err := crawler.Crawl(ctx, server.URL+"/")
				if err != nil {
					t.Fatal(err)
				}
				mu.Lock()
				defer mu.Unlock()
				for _, candidate := range []struct {
					path string
					want bool
				}{{versioned, true}, {plain, input.plain}} {
					wantRequests := 0
					if candidate.want {
						wantRequests = 1
					}
					if got := wire["GET "+candidate.path]; got != wantRequests {
						t.Errorf("wire GET %s = %d, want %d; requests=%v", candidate.path, got, wantRequests, wire)
					}
					for _, stream := range []struct {
						name string
						rows []Result
					}{{"results", results}, {"discoveries", discoveries}} {
						found := false
						for _, row := range stream.rows {
							if row.URL == server.URL+candidate.path && row.Method == http.MethodGet {
								found = true
								if row.Referer == "" || !strings.HasPrefix(row.Referer, server.URL+"/") {
									t.Errorf("%s lost source evidence: %+v", stream.name, row)
								}
							}
						}
						if found != candidate.want {
							t.Errorf("%s contains %s = %v, want %v", stream.name, candidate.path, found, candidate.want)
						}
					}
				}
			})
		}
	}
}
