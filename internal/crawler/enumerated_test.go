package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestGuardedEnumGETRequestsAreActuallyFetched(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.URL.Path]++
		mu.Unlock()
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<script>const formats={json:1,xml:1};async function load(format){if(!(format in formats))return;const result=await fetch(`/payload/${format}`);}</script>")
		} else {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"ok":true}`)
		}
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	opts.MaxDepth = 1
	opts.MaxURLs = 8
	opts.Concurrency = 1
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err = c.Crawl(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if seen["/payload/json"] != 1 || seen["/payload/xml"] != 1 || len(seen) != 3 {
		t.Fatalf("actual enum requests: %v", seen)
	}
}
