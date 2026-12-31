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
	for _, entry := range []string{"/", "/robots.txt", "/sitemap.xml", "/llms.txt"} {
		t.Run(entry, func(t *testing.T) {
			var destinationHits atomic.Int64
			var relayHits atomic.Int64
			destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				destinationHits.Add(1)
				fmt.Fprint(w, "outside")
			}))
			defer destination.Close()
			source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == entry {
					http.Redirect(w, r, "/relay", http.StatusTemporaryRedirect)
					return
				}
				if r.URL.Path == "/relay" {
					relayHits.Add(1)
					if r.Header.Get("Authorization") != "Bearer local" {
						t.Error("same-origin authentication lost before the scope boundary")
					}
					http.Redirect(w, r, destination.URL+"/outside", http.StatusFound)
					return
				}
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprint(w, "<h1>Home</h1>")
			}))
			defer source.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = entry == "/robots.txt", entry == "/sitemap.xml", entry == "/llms.txt"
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
			if destinationHits.Load() != 0 || relayHits.Load() == 0 {
				t.Fatalf("out-of-scope hits=%d, allowed relay hits=%d", destinationHits.Load(), relayHits.Load())
			}
		})
	}
}

func TestRedirectHonorsIncludeAndExcludeFilters(t *testing.T) {
	for _, include := range []bool{false, true} {
		t.Run(fmt.Sprintf("include=%t", include), func(t *testing.T) {
			var blocked atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/allowed/start":
					http.Redirect(w, r, "/allowed/relay", 302)
				case "/allowed/relay":
					http.Redirect(w, r, "/blocked", 308)
				default:
					blocked.Add(1)
				}
			}))
			defer srv.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			if include {
				opts.IncludeRegex = []*regexp.Regexp{regexp.MustCompile("/allowed/")}
			} else {
				opts.ExcludeRegex = []*regexp.Regexp{regexp.MustCompile("/blocked$")}
			}
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			rows, err := c.Crawl(context.Background(), srv.URL+"/allowed/start")
			if err != nil || blocked.Load() != 0 {
				t.Fatalf("blocked hits=%d err=%v", blocked.Load(), err)
			}
			found := false
			for _, row := range rows {
				if row.StatusCode == 308 && row.URL == srv.URL+"/allowed/relay" {
					found = true
				}
			}
			if !found {
				t.Fatalf("denied redirect response lost: %+v", rows)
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
