package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTraversalStrategyControlsBudgetCoverage(t *testing.T) {
	for _, tc := range []struct{ strategy, want string }{{"breadth-first", "/b"}, {"depth-first", "/leaf"}} {
		var fetched []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fetched = append(fetched, r.URL.Path)
			w.Header().Set("Content-Type", "text/html")
			switch r.URL.Path {
			case "/":
				fmt.Fprint(w, `<a href="/a">a</a><a href="/b">b</a>`)
			case "/a":
				fmt.Fprint(w, `<a href="/leaf">leaf</a>`)
			}
		}))
		opts := testNoProbeOptions()
		opts.FollowRobots = false
		opts.FollowSitemap = false
		opts.FollowLLMS = false
		opts.Strategy = tc.strategy
		opts.MaxURLs = 3
		opts.MaxDepth = 2
		opts.Concurrency = 1
		c, err := New(opts)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Crawl(context.Background(), server.URL)
		c.Close()
		server.Close()
		if err != nil {
			t.Fatal(err)
		}
		if len(fetched) != 3 || fetched[2] != tc.want {
			t.Fatalf("%s: %v", tc.strategy, fetched)
		}
		if c.Completion().Complete {
			t.Fatal("URL budget was not reported")
		}
	}
	opts := DefaultOptions()
	opts.Strategy = "invalid"
	if _, err := New(opts); err == nil || !strings.Contains(err.Error(), "strategy") {
		t.Fatal("invalid strategy accepted")
	}
}
