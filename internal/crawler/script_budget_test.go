package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAPIBurstDoesNotStarveApplicationScripts(t *testing.T) {
	var mu sync.Mutex
	wire := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		wire[r.URL.Path]++
		mu.Unlock()
		switch {
		case r.URL.Path == "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script src="/main.js"></script>`)
			for i := 0; i < 4; i++ {
				fmt.Fprintf(w, `<script src="/root-%d.js"></script>`, i)
			}
		case r.URL.Path == "/main.js":
			w.Header().Set("Content-Type", "application/javascript")
			for i := 0; i < 90; i++ {
				fmt.Fprintf(w, `fetch("/api/items/%d");`, i)
			}
			fmt.Fprint(w, `window.open("/reports/");window.open("/dashboard/");`)
		case r.URL.Path == "/reports/" || r.URL.Path == "/dashboard/":
			w.Header().Set("Content-Type", "text/html")
			for i := 0; i < 4; i++ {
				fmt.Fprintf(w, `<script src="./script-%d.js"></script>`, i)
			}
			fmt.Fprint(w, `<script src="./script-0.js"></script><a href="./too-deep/">More</a>`)
		case strings.HasSuffix(r.URL.Path, ".js"):
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `void 0;`)
		case strings.HasPrefix(r.URL.Path, "/api/items/"):
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{}`)
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.RouteExec = false
	opts.Concurrency = 1
	opts.MaxURLs = 40
	opts.MaxDepth = 1
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	results, err := c.Crawl(ctx, srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	count, apis := 0, 0
	for path, n := range wire {
		count += n
		if n != 1 {
			t.Errorf("duplicate fetch %s: %d", path, n)
		}
		if strings.HasPrefix(path, "/api/") {
			apis += n
		}
	}
	if count > 40 || apis < 10 {
		t.Fatalf("budget or API starvation: total=%d api=%d", count, apis)
	}
	for _, prefix := range []string{"/root-", "/reports/script-", "/dashboard/script-"} {
		for i := 0; i < 4; i++ {
			path := fmt.Sprintf("%s%d.js", prefix, i)
			if wire[path] != 1 {
				t.Errorf("script starved: %s (%v)", path, wire)
			}
		}
	}
	known := map[string]bool{}
	for _, r := range results {
		if r.Method == "GET" {
			known[r.URL] = true
		}
	}
	for i := 0; i < 90; i++ {
		if !known[fmt.Sprintf("%s/api/items/%d", srv.URL, i)] {
			t.Fatalf("unrequested API evidence lost: %d", i)
		}
	}
}

func TestAPIBudgetRotationPersistsAcrossWaves(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var pending []task
	for i := 0; i < 100; i++ {
		pending = append(pending, task{url: &url.URL{Scheme: "https", Host: "example.test", Path: fmt.Sprintf("/api/items/%d", i)}, method: "GET", source: "js-ast:goja", evidence: "request-call", confidence: "certain"})
	}
	for i := 0; i < 40; i++ {
		pending = append(pending, task{url: &url.URL{Scheme: "https", Host: "example.test", Path: fmt.Sprintf("/assets/chunk-%d.js", i)}, method: "GET", source: "chunk:webpack.u", kind: "chunk"})
		pending = append(pending, task{url: &url.URL{Scheme: "https", Host: "example.test", Path: fmt.Sprintf("/pages/%d", i)}, method: "GET", source: "a"})
	}
	calls, resources, pages := 0, 0, 0
	for i := 0; i < 6; i++ {
		ordered := c.fairFrontier(pending)
		selected := ordered[:5]
		c.rememberSchedule(selected)
		for _, r := range selected {
			switch {
			case observedJSGETRequest(r):
				calls++
			case resourceTask(r):
				resources++
			default:
				pages++
			}
		}
		pending = ordered[5:]
	}
	if calls != 24 || resources != 4 || pages != 2 {
		t.Fatalf("unfair persistent rotation: api=%d resources=%d pages=%d", calls, resources, pages)
	}
	if len(pending) != 150 {
		t.Fatalf("scheduler discarded tasks: %d", len(pending))
	}
}
