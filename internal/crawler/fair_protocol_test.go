package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResourceGraphDoesNotHoldNextPageLayer(t *testing.T) {
	for _, prefix := range []string{"/alpha", "/unrelated"} {
		seen := map[string]bool{}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen[r.URL.Path] = true
			w.Header().Set("Content-Type", "text/html")
			switch r.URL.Path {
			case "/":
				fmt.Fprintf(w, `<a href="%s/parent">parent</a>`, prefix)
				for i := 0; i < 60; i++ {
					fmt.Fprintf(w, `<script src="/assets/%d.js"></script>`, i)
				}
			case prefix + "/parent":
				fmt.Fprintf(w, `<a href="%s/child">child</a>`, prefix)
			default:
				if strings.HasSuffix(r.URL.Path, ".js") {
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `export const value=1;`)
				}
			}
		}))
		opts := testNoProbeOptions()
		opts.FollowRobots = false
		opts.FollowSitemap = false
		opts.FollowLLMS = false
		opts.Concurrency = 1
		opts.MaxURLs = 10
		opts.MaxDepth = 2
		c, err := New(opts)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Crawl(context.Background(), srv.URL)
		c.Close()
		srv.Close()
		if err != nil || !seen[prefix+"/child"] || len(seen) > 10 || !seen["/assets/0.js"] {
			t.Fatalf("%v %v", err, seen)
		}
		if len(c.Completion().Unvisited) == 0 {
			t.Fatal("pending budget evidence missing")
		}
		for _, p := range c.Completion().Unvisited {
			if seen[strings.TrimPrefix(p.URL, srv.URL)] || p.Reason != "url_limit" {
				t.Fatalf("bad pending %+v", p)
			}
		}
	}
}

func TestCrawlerSendsFlightHeadersAndParsesResponse(t *testing.T) {
	flight, ordinary, model := false, false, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<script>self.__next_f.push([0]);</script><a href="/learn">learn</a>`)
		case "/learn":
			if r.Header.Get("Rsc") == "1" {
				flight = true
				if r.Header.Get("Next-Router-Prefetch") != "1" || r.Header.Get("Next-Url") != "/" {
					t.Error("missing protocol context")
				}
				w.Header().Set("Content-Type", "text/x-component")
				fmt.Fprint(w, "0:{\"href\":\"/from-flight\"}\n")
			} else {
				ordinary = true
			}
		case "/from-flight":
			model = true
		}
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	opts.Concurrency = 1
	opts.MaxDepth = 2
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err = c.Crawl(context.Background(), srv.URL)
	if err != nil || !flight || !ordinary || !model {
		t.Fatalf("%v flight=%v html=%v model=%v", err, flight, ordinary, model)
	}
}
