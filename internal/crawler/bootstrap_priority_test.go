package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLLMSHubNotStarvedAfterSeenRegistration(t *testing.T) {
	var fetched []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/llms.txt" {
			for i := 0; i < 100; i++ {
				fmt.Fprintf(w, "- [doc](/docs/%03d)\n", i)
			}
			fmt.Fprint(w, "- [playground](/playground)\n")
			return
		}
		fetched = append(fetched, r.URL.Path)
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/" {
			fmt.Fprint(w, `<script src="/app.js"></script><a href="/playground">playground</a>`)
		}
		if r.URL.Path == "/playground" {
			fmt.Fprint(w, `<a href="/playground/example">example</a>`)
		}
	}))
	defer server.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = true
	opts.MaxURLs = 3
	opts.Concurrency = 1
	opts.MaxDepth = 2
	var found bool
	opts.OnDiscovery = func(r Result) {
		if strings.HasSuffix(r.URL, "/playground/example") {
			found = true
		}
	}
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err = c.Crawl(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatalf("llms seen state prevented hub navigation: %v", fetched)
	}
}
