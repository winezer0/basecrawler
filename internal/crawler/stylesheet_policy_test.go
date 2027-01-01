package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestExcludedStylesheetKeepsIndependentDiscovery(t *testing.T) {
	var mu sync.Mutex
	wire := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		wire[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<link rel="stylesheet" href="/theme.css"><button>Run</button><script type="module" src="/main.js"></script>`)
		case "/main.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `document.querySelector("button").onclick=()=>fetch(["/forbidden","click"].join("-"));
document.querySelector("link").onload=()=>fetch(["/forbidden","load"].join("-"));
setTimeout(()=>fetch(["/independent","timer"].join("-")),10);`)
		case "/independent-timer":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{}`)
		default:
			t.Errorf("unexpected request: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.Concurrency, opts.MaxURLs, opts.MaxDepth = 1, 10, 2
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
	if wire["/independent-timer"] != 1 || wire["/theme.css"] != 0 {
		t.Fatalf("unexpected requests: %v", wire)
	}
	for _, r := range results {
		if strings.HasSuffix(r.URL, ".css") {
			t.Fatalf("CSS leaked to results: %+v", r)
		}
	}
	completion := c.Completion()
	if completion.Complete || completion.Status != "limited" {
		t.Fatalf("policy limitation hidden or misclassified: %+v", completion)
	}
	found := false
	for _, r := range completion.Reasons {
		if r.Code == "execution_stylesheet_unverified" {
			found = true
		}
		if r.Code == "analysis_failure" || r.Code == "execution_dependency_unavailable" {
			t.Fatalf("policy treated as missing JS: %+v", completion.Reasons)
		}
	}
	if !found {
		t.Fatalf("missing stylesheet limitation: %+v", completion.Reasons)
	}
}

func TestExcludedStylesheetTimerIsPolicyLimited(t *testing.T) {
	var forbidden atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			forbidden.Add(1)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<link rel="stylesheet" href="/theme.css"><div id="loading">Loading</div><script>setTimeout(()=>{if(getComputedStyle(document.getElementById('loading')).display==='block')fetch('/must-not-send');},10);</script>`)
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.Concurrency, opts.MaxURLs = 1, 5
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Crawl(context.Background(), srv.URL+"/"); err != nil {
		t.Fatal(err)
	}
	completion := c.Completion()
	if forbidden.Load() != 0 || completion.Status != "limited" || completion.Complete {
		t.Fatalf("unexpected requests or status: %d %+v", forbidden.Load(), completion)
	}
	found := false
	for _, reason := range completion.Reasons {
		if reason.Code == "analysis_failure" {
			t.Fatalf("policy exception misclassified: %+v", completion)
		}
		if reason.Code == "execution_stylesheet_unverified" {
			found = true
		}
	}
	if !found {
		t.Fatalf("stylesheet boundary missing: %+v", completion)
	}
}
