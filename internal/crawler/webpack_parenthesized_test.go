package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestWebpackParenthesizedLookupHTTPDiscovery(t *testing.T) {
	for _, runtimeExec := range []bool{false, true} {
		for _, valid := range []bool{false, true} {
			t.Run(fmt.Sprintf("exec=%t/valid=%t", runtimeExec, valid), func(t *testing.T) {
				var mu sync.Mutex
				hits := map[string]int{}
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					mu.Lock()
					hits[r.Method+" "+r.URL.Path]++
					mu.Unlock()
					switch r.URL.Path {
					case "/":
						w.Header().Set("Content-Type", "text/html")
						fmt.Fprint(w, `<script src="/runtime.js"></script>`)
					case "/runtime.js":
						w.Header().Set("Content-Type", "text/javascript")
						index := "id"
						if !valid {
							index = "unknown"
						}
						fmt.Fprintf(w, `var __webpack_require__={};__webpack_require__.p="/assets/";__webpack_require__.u=id=>"chunk-"+id+"."+({23:"known"})[%s]+".js";`, index)
					case "/assets/chunk-23.known.js":
						w.Header().Set("Content-Type", "text/javascript")
						fmt.Fprint(w, `fetch('/api/proven');`)
					case "/api/proven":
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(http.StatusForbidden)
						fmt.Fprint(w, `{}`)
					default:
						t.Errorf("unproven request: %s %s", r.Method, r.URL)
						http.NotFound(w, r)
					}
				}))
				defer srv.Close()
				o := testNoProbeOptions()
				o.FollowRobots, o.FollowSitemap, o.FollowLLMS = false, false, false
				o.Concurrency, o.MaxURLs, o.RouteExec = 1, 10, runtimeExec
				c, err := New(o)
				if err != nil {
					t.Fatal(err)
				}
				defer c.Close()
				rows, err := c.Crawl(context.Background(), srv.URL+"/")
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, row := range rows {
					found = found || row.URL == srv.URL+"/api/proven" && row.StatusCode == http.StatusForbidden
				}
				mu.Lock()
				defer mu.Unlock()
				if valid && (!found || len(hits) != 4 || hits["GET /assets/chunk-23.known.js"] != 1) || !valid && (found || len(hits) != 2) {
					t.Fatalf("found=%t requests=%v", found, hits)
				}
			})
		}
	}
}
