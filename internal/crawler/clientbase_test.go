package crawler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSourceMapClientBaseBudgetAndScope(t *testing.T) {
	for _, tc := range []struct {
		name     string
		budget   int
		outside  bool
		resolved bool
	}{
		{"budget_one", 1, false, false}, {"compiled_context", 2, false, true}, {"outside_scope", 2, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var server *httptest.Server
			var requests []string
			body, _ := json.Marshal(map[string]any{"version": 3, "sources": []string{"api.ts"}, "sourcesContent": []string{`const api=axios.create({baseURL:import.meta.env.VITE_API_BASE_URL}); const id=unknownID(); api.post('/api/widgets/'+id,{name:'x'});`}})
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests = append(requests, r.URL.Path)
				switch r.URL.Path {
				case "/index.js.map":
					w.Header().Set("Content-Type", "application/json")
					w.Write(body)
				case "/index.js":
					b := server.URL + "/v2"
					if tc.outside {
						b = "https://outside.invalid/v2"
					}
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprintf(w, `const api=axios.create({baseURL:%q});`, b)
				default:
					t.Errorf("unexpected navigation: %s", r.URL)
				}
			}))
			defer server.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots = false
			opts.FollowSitemap = false
			opts.FollowLLMS = false
			opts.MaxURLs = tc.budget
			opts.MaxDepth = 0
			opts.Concurrency = 1
			opts.Scope = ScopeSameHost
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			rows, err := c.Crawl(context.Background(), server.URL+"/index.js.map")
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, r := range rows {
				if r.APIBaseURL != "" && strings.Contains(r.URL, "/v2/api/widgets/") {
					found = true
					if r.Method != "POST" || r.OriginalURL == "" || r.APIBaseEvidence != server.URL+"/index.js" {
						t.Fatalf("lost evidence: %+v", r)
					}
				}
			}
			if found != tc.resolved {
				t.Fatalf("resolved=%v want=%v rows=%+v", found, tc.resolved, rows)
			}
			if len(requests) != tc.budget {
				t.Fatalf("budget mismatch: %v", requests)
			}
		})
	}
}
