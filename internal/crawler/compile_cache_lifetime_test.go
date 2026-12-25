package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/winezer0/basecrawler/internal/routeexec"
)

func TestCompileCacheReleasedAfterCrawl(t *testing.T) {
	for _, tc := range []struct {
		name  string
		limit int
	}{{"normal", 10}, {"limited", 2}} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, `<script src="/app.js"></script>`)
				case "/app.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `fetch("/api/observed");`)
				case "/api/observed":
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{}`)
				default:
					t.Errorf("unexpected request %s", r.URL)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			o := testNoProbeOptions()
			o.Concurrency = 1
			o.MaxURLs = tc.limit
			o.FollowRobots = false
			o.FollowSitemap = false
			o.FollowLLMS = false
			c, err := New(o)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			c.moduleExecOptions(srv.URL + "/app.js")
			if c.compileCache == nil {
				t.Fatal("cache not initialized")
			}
			results, err := c.Crawl(context.Background(), srv.URL+"/")
			if err != nil {
				t.Fatal(err)
			}
			if c.compileCache != nil {
				t.Fatal("compile cache retained after crawl")
			}
			if len(results) == 0 || len(c.Completion().Requests) == 0 {
				t.Fatal("results/completion lost during release")
			}
			if _, err = c.Crawl(context.Background(), srv.URL+"/"); err == nil {
				t.Fatal("one-shot crawl contract lost")
			}
		})
	}
}

func TestCompileCacheReleasedOnEarlyExit(t *testing.T) {
	for _, name := range []string{"invalid-seed", "cancelled"} {
		t.Run(name, func(t *testing.T) {
			c, err := New(testNoProbeOptions())
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			c.compileCache = &routeexec.CompileCache{}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			seed := "%zz"
			if name == "cancelled" {
				cancel()
				seed = "https://example.test/"
			}
			_, _ = c.Crawl(ctx, seed)
			if c.compileCache != nil {
				t.Fatal("cache retained after early exit")
			}
		})
	}
}

func TestCompileCacheReleasedOnClose(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	c.compileCache = &routeexec.CompileCache{}
	for i := 0; i < 2; i++ {
		if err = c.Close(); err != nil {
			t.Fatal(err)
		}
		if c.compileCache != nil {
			t.Fatal("cache retained after close")
		}
	}
}
