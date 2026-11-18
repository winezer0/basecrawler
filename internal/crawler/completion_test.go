package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestExecutionSourceLimitPreservesStaticRoutes(t *testing.T) {
	opts := testNoProbeOptions()
	opts.RouteExec = true
	opts.ExtractChunkGraph = true
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	routes := c.extractRouteGraph([]byte(esmExecBundle+strings.Repeat(" ", 2<<20)), "https://example.test/app.js")
	found := false
	for _, r := range routes {
		if r.Raw == "/static" {
			found = true
		}
	}
	if !found {
		t.Fatal("execution size limit discarded static routes")
	}
	c.finishCompletion(context.Background(), nil)
	got := c.Completion()
	if got.Status != "limited" || got.Complete {
		t.Fatalf("execution limit misclassified: %+v", got)
	}
	if len(got.Reasons) != 1 || got.Reasons[0].Code != "execution_source_limit" {
		t.Fatalf("unexpected reason: %+v", got.Reasons)
	}
}

func TestExecutionErrorRemainsAnalysisFailure(t *testing.T) {
	opts := testNoProbeOptions()
	opts.RouteExec = true
	opts.ExtractChunkGraph = true
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.extractRouteGraph([]byte("throw new Error('broken');\n"+esmExecBundle), "https://example.test/broken.js")
	c.finishCompletion(context.Background(), nil)
	got := c.Completion()
	if got.Status != "partial_failure" || len(got.Reasons) != 1 || got.Reasons[0].Code != "analysis_failure" {
		t.Fatalf("actual execution failure hidden: %+v", got)
	}
}

func TestSvelteDataRequestsAreScheduled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/__data.json") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{}`)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<script>__sveltekit_example={};kit.start(app,element,{node_ids:[0,2],data:[{type:"data",data:{},uses:{}},{type:"data",data:{},uses:{}}]});</script>`)
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.MaxDepth = 1
	opts.MaxURLs = 10
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	results, err := c.Crawl(context.Background(), srv.URL+"/docs?show=input")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if strings.Contains(r.URL, "/docs/__data.json?") && strings.Contains(r.URL, "show=input") && r.StatusCode == 200 {
			return
		}
	}
	t.Fatalf("hydration candidates were not requested: %+v", results)
}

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
