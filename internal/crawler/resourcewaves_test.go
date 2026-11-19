package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestResourceClosureIsFetchedWithinFixedBudget(t *testing.T) {
	for _, prefix := range []string{"/components/", "/other/deployment/"} {
		var mu sync.Mutex
		seen := map[string]int{}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			seen[r.URL.Path]++
			mu.Unlock()
			w.Header().Set("Content-Type", "text/html")
			switch r.URL.Path {
			case "/":
				fmt.Fprintf(w, `<link rel="import" href="%sone.html">`, prefix)
				for i := 0; i < 80; i++ {
					fmt.Fprintf(w, `<a href="/page/%03d">p</a>`, i)
				}
			case prefix + "one.html":
				fmt.Fprintf(w, `<link rel="import" href="%stwo.html">`, prefix)
			case prefix + "two.html":
				fmt.Fprintf(w, `<link rel="import" href="%sthree.html">`, prefix)
			case prefix + "three.html":
				fmt.Fprint(w, `<a href="/leaf">leaf</a>`)
			}
		}))
		opts := testNoProbeOptions()
		opts.FollowRobots = false
		opts.FollowSitemap = false
		opts.FollowLLMS = false
		opts.MaxDepth = 1
		opts.MaxURLs = 12
		opts.Concurrency = 1
		opts.StableHostQuota = true
		c, err := New(opts)
		if err != nil {
			t.Fatal(err)
		}
		results, err := c.Crawl(context.Background(), srv.URL)
		c.Close()
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if seen[prefix+"three.html"] != 1 || c.Completion().RequestsAttempted > 12 {
			t.Fatalf("dependency starved or exceeded budget: %v %+v", seen, c.Completion())
		}
		found := false
		for _, r := range results {
			if r.URL == srv.URL+"/leaf" {
				found = true
			}
		}
		// The leaf may be discovered without an available fetch slot.
		if !found {
			t.Log("leaf request remains subject to page/depth/fetch budgets")
		}
	}
}

func TestResourceWavesScheduleHydrationPageEveryWave(t *testing.T) {
	var mu sync.Mutex
	var requested []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requested = append(requested, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/plain")
		_, _ = fmt.Fprint(w, "ok")
	}))
	defer server.Close()

	opts := testNoProbeOptions()
	opts.Concurrency = 1
	opts.RateLimit = 0
	opts.Timeout = 2 * time.Second
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	makeTask := func(path, source string) task {
		u, err := url.Parse(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		return task{url: u, source: source, depth: 1, deferPage: source == "inline-json:nuxt-data"}
	}
	var pending []task
	for i := 0; i < 12; i++ {
		asset := makeTask(fmt.Sprintf("/assets/app-%02d.js", i), "script")
		asset.kind, asset.tag, asset.attribute = "resource", "script", "src"
		pending = append(pending, asset)
	}
	for i := 0; i < 12; i++ {
		pending = append(pending, makeTask(fmt.Sprintf("/docs/page-%02d/", i), "a"))
	}
	for i := 0; i < 12; i++ {
		pending = append(pending, makeTask(fmt.Sprintf("/docs/hydrated-%02d/", i), "inline-json:nuxt-data"))
	}

	c.runResourceLevel(context.Background(), pending)

	mu.Lock()
	firstWaves := append([]string(nil), requested[:15]...)
	mu.Unlock()
	hydrationPages := 0
	for _, path := range firstWaves {
		if strings.HasPrefix(path, "/docs/hydrated-") {
			hydrationPages++
		}
	}
	if hydrationPages != 6 {
		t.Fatalf("first three five-request waves visited %d hydration pages, want two per wave: %v", hydrationPages, firstWaves)
	}
}
