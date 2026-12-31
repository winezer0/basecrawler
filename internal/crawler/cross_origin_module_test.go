package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync/atomic"
	"testing"
)

func TestCrossOriginCachedModuleCannotBypassScopeOrPostPolicy(t *testing.T) {
	for _, allow := range []bool{false, true} {
		t.Run(fmt.Sprint(allow), func(t *testing.T) {
			var outsideHits, moduleHits, postHits atomic.Int64
			outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { outsideHits.Add(1) }))
			defer outside.Close()
			cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				moduleHits.Add(1)
				w.Header().Set("Content-Type", "text/javascript")
				fmt.Fprintf(w, `fetch(%q);fetch('/submit',{method:'POST',body:'observed'});export const ready=true;`, outside.URL+"/must-not-send")
			}))
			defer cdn.Close()
			page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "POST" {
					postHits.Add(1)
				}
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprintf(w, `<script type="module" src="%s/entry.js"></script>`, cdn.URL)
			}))
			defer page.Close()
			opts := testNoProbeOptions()
			opts.RouteExec = true
			opts.JSEngine = JSEngineGoja
			opts.Concurrency = 1
			opts.MaxURLs = 20
			opts.MaxDepth = 3
			opts.FollowRobots = false
			opts.FollowSitemap = false
			opts.FollowLLMS = false
			pattern := regexp.QuoteMeta(page.URL)
			if allow {
				pattern += "|" + regexp.QuoteMeta(cdn.URL)
			}
			opts.Scope = ScopeRegex
			opts.ScopeRegex = regexp.MustCompile("^(?:" + pattern + ")/")
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			_, err = c.Crawl(context.Background(), page.URL+"/")
			if err != nil {
				t.Fatal(err)
			}
			if outsideHits.Load() != 0 || postHits.Load() != 0 {
				t.Fatalf("outside=%d post=%d", outsideHits.Load(), postHits.Load())
			}
			if allow && moduleHits.Load() == 0 {
				t.Fatal("allowed module not downloaded")
			}
			if !allow && moduleHits.Load() != 0 {
				t.Fatal("excluded module downloaded")
			}
		})
	}
}
