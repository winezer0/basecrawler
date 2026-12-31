package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync/atomic"
	"testing"

	"github.com/winezer0/basecrawler/frontier"
)

func TestRedirectUsesFrontierScopeForPageAndBootstrap(t *testing.T) {
	for _, robots := range []bool{false, true} {
		t.Run(fmt.Sprintf("robots=%t", robots), func(t *testing.T) {
			var destinationHits atomic.Int64
			destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				destinationHits.Add(1)
				fmt.Fprint(w, "outside")
			}))
			defer destination.Close()
			source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !robots || r.URL.Path == "/robots.txt" {
					http.Redirect(w, r, destination.URL+"/outside", http.StatusFound)
					return
				}
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprint(w, "<h1>Home</h1>")
			}))
			defer source.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = robots, false, false
			opts.Scope, opts.Concurrency = frontier.SameHost, 1
			opts.Headers = http.Header{"Authorization": {"Bearer local"}}
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if _, err = c.Crawl(context.Background(), source.URL+"/"); err != nil {
				t.Fatal(err)
			}
			if destinationHits.Load() != 0 {
				t.Fatalf("out-of-scope redirect reached server: %d", destinationHits.Load())
			}
		})
	}
}

func TestRedirectHonorsSameHostPathScope(t *testing.T) {
	var outside atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/allowed/start" {
			http.Redirect(w, r, "/outside", http.StatusTemporaryRedirect)
			return
		}
		outside.Add(1)
		fmt.Fprint(w, "outside")
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.Scope = frontier.URLRegex
	opts.ScopeRegex = regexp.MustCompile("^" + regexp.QuoteMeta(srv.URL+"/allowed/"))
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rows, err := c.Crawl(context.Background(), srv.URL+"/allowed/start")
	if err != nil || outside.Load() != 0 {
		t.Fatalf("outside=%d err=%v rows=%+v", outside.Load(), err, rows)
	}
	if len(rows) == 0 || rows[0].StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("redirect response lost: %+v", rows)
	}
}
