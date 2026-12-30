package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestCustomURLInitializationKeepsHTTPAdmission(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.Method+" "+r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script type="module" src="/entry.js"></script>`)
		case "/entry.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `export const routes=[];new URL("internal://");const marker=new URL("app+settings://proven");
fetch(new URL("app+settings://records/path"));
fetch("/api/"+marker.hostname);`)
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
	o.Concurrency, o.MaxURLs = 1, 10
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
		if strings.HasPrefix(row.URL, "internal:") || strings.HasPrefix(row.URL, "app+settings:") {
			t.Fatalf("non-HTTP result promoted: %+v", row)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if !found || len(hits) != 3 || hits["GET /api/proven"] != 1 {
		t.Fatalf("found=%t requests=%v", found, hits)
	}
}
