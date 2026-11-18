package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestGETFormDefaultsAreActuallyRequestedWithoutTestfill(t *testing.T) {
	for _, prefix := range []string{"/search", "/mounted/lookup"} {
		var mu sync.Mutex
		seen := map[string]int{}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			seen[r.URL.RequestURI()]++
			mu.Unlock()
			w.Header().Set("Content-Type", "text/html")
			if r.URL.Path == prefix {
				fmt.Fprint(w, `<base href="/wrong/"><form action="" method="get"><input name="q"></form><form action="/submit?old=1"><input name="choice" value="a+b"></form>`)
			}
		}))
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
		_, err = c.Crawl(context.Background(), srv.URL+prefix+"?old=1")
		c.Close()
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if seen[prefix+"?q="] != 1 || seen["/submit?choice=a%2Bb"] != 1 || seen["/submit?old=1"] != 0 {
			t.Fatalf("actual requests: %v", seen)
		}
	}
}
