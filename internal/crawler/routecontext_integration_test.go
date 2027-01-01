package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestObservedSPAItemRouteExpandsStaticAPIPathTemplate(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/", "/items/item-01":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<html><body><a href="/items/item-01">Item 01</a><script src="/app.js"></script></body></html>`)
		case "/app.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `(self.webpackChunkapp=self.webpackChunkapp||[]).push([["app"],{101:function(){fetch("/api/items/"+itemId);}}]);`)
		case "/api/items/item-01":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"item-01"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	opts := testNoProbeOptions()
	opts.MaxDepth = 2
	opts.MaxResourceDepth = 4
	opts.MaxURLs = 30
	opts.Concurrency = 1
	opts.PerHostConcurrency = 1
	// Observed entity values must resolve even when placeholder probes are off.
	opts.RouteExpand = false
	opts.Timeout = 3 * time.Second
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	results, err := c.Crawl(ctx, server.URL)
	if err != nil {
		t.Fatalf("Crawl: %v", err)
	}
	found := false
	for _, result := range results {
		if result.URL == server.URL+"/api/items/item-01" && result.Method == "GET" {
			found = true
		}
	}
	if !found {
		c.mu.Lock()
		var contexts, modules, replayed []string
		for _, context := range c.routeContexts {
			contexts = append(contexts, context.String())
		}
		for source := range c.moduleBodies {
			modules = append(modules, source)
		}
		for source, done := range c.moduleReplayed {
			if done {
				replayed = append(replayed, source)
			}
		}
		var expanded []string
		for key := range c.routeContextExpanded {
			expanded = append(expanded, key)
		}
		c.mu.Unlock()
		mu.Lock()
		hits := make(map[string]int, len(seen))
		for path, count := range seen {
			hits[path] = count
		}
		mu.Unlock()
		t.Fatalf("observed route value did not resolve API template; contexts=%v modules=%v replayed=%v expanded=%v hits=%v results=%+v", contexts, modules, replayed, expanded, hits, results)
	}
	mu.Lock()
	defer mu.Unlock()
	// A real entity value proves the URL, not that a registered module factory
	// has run. Without conditional probes this remains discovery evidence.
	if seen["/api/items/item-01"] != 0 {
		t.Fatalf("uninvoked factory sent an API request with probes disabled; hits=%v", seen)
	}
	if seen["/api/items/1"] != 0 {
		t.Fatalf("crawler used a guessed route parameter: %v", seen)
	}
}
