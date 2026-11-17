package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTraversalCompletion(t *testing.T) {
	for _, tc := range []struct {
		name   string
		quota  int
		status string
	}{{"normal", 0, "complete"}, {"quota", 1, "limited"}, {"failure", 0, "partial_failure"}} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				if tc.name == "failure" {
					w.WriteHeader(503)
					return
				}
				if r.URL.Path == "/" {
					fmt.Fprint(w, `<a href="/child">child</a>`)
				}
			}))
			defer srv.Close()
			opts := testNoProbeOptions()
			opts.MaxDepth = 3
			opts.MaxURLs = tc.quota
			opts.Concurrency = 1
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if c.Completion().Complete {
				t.Fatal("unstarted crawler marked complete")
			}
			_, _ = c.Crawl(context.Background(), srv.URL)
			got := c.Completion()
			if got.Status != tc.status {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestCompletionTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer srv.Close()
	opts := testNoProbeOptions()
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, _ = c.Crawl(ctx, srv.URL)
	if got := c.Completion(); got.Status != "timed_out" || got.Complete {
		t.Fatalf("timeout hidden: %+v", got)
	}
}
