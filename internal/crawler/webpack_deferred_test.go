package crawler

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/winezer0/basecrawler/fetcher"
	"golang.org/x/net/html"
)

func TestDeferredWebpackHTTP(t *testing.T) {
	runtime, err := os.ReadFile("../../parse/testdata/webpack_deferred_runtime.js")
	if err != nil {
		t.Fatal(err)
	}
	entry, err := os.ReadFile("../../parse/testdata/webpack_deferred_entry.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		attributes string
		budget     int
		missing    bool
		want       int
	}{
		{"complete", "defer", 30, false, 2},
		{"async", "async", 30, false, 0},
		{"budget", "defer", 3, false, 0},
		{"unavailable", "defer", 30, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			counts := map[string]int{}
			var mu sync.Mutex
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				counts[r.URL.Path]++
				mu.Unlock()
				w.Header().Set("Content-Type", "application/javascript")
				switch r.URL.Path {
				case "/":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprintf(w, `<script %s src="/runtime.js"></script><script %s src="/entry.js"></script>`, tc.attributes, tc.attributes)
				case "/runtime.js":
					w.Write(runtime)
				case "/entry.js":
					if tc.missing {
						http.NotFound(w, r)
					} else {
						w.Write(entry)
					}
				case "/fixture/split/chunks/catalog.js":
					fmt.Fprint(w, `fetch("/api/catalog");`)
				case "/fixture/split/chunks/profile.js":
					fmt.Fprint(w, `fetch("/api/profile");`)
				case "/api/catalog", "/api/profile":
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{"ok":true}`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			opts := testNoProbeOptions()
			opts.MaxDepth, opts.MaxURLs, opts.Concurrency = 8, tc.budget, 1
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			results, err := c.Crawl(context.Background(), srv.URL+"/")
			if err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			hits := counts["/api/catalog"] + counts["/api/profile"]
			if hits != tc.want {
				t.Fatalf("API GET hits=%d want=%d counts=%v results=%+v", hits, tc.want, counts, results)
			}
			if counts["/runtime.js"] != 1 || counts["/entry.js"] != 1 {
				t.Fatalf("scripts not fetched once: %v", counts)
			}
		})
	}
}

func TestDeferredWebpackOwnershipAndCompleteness(t *testing.T) {
	runtime, _ := os.ReadFile("../../parse/testdata/webpack_deferred_runtime.js")
	entry, _ := os.ReadFile("../../parse/testdata/webpack_deferred_entry.js")
	for _, tc := range []struct {
		name               string
		foreign, truncated bool
		want               int
	}{
		{"same-page", false, false, 2}, {"foreign-page", true, false, 0}, {"truncated", false, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := testNoProbeOptions()
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			page, _ := url.Parse("https://example.test/app/")
			c.frontier.AddSeed(page)
			foreign, _ := url.Parse("https://example.test/other/")
			key := page.String() + "#basecrawler-html-classic-entry"
			c.moduleDeferredScripts = map[string][]string{key: {page.String() + "runtime.js", page.String() + "entry.js"}}
			c.rememberModuleBody(key, []byte("export const documentEntry=true;"), task{documentURL: page})
			for i, body := range [][]byte{runtime, entry} {
				u, _ := url.Parse(c.moduleDeferredScripts[key][i])
				owner := page
				if tc.foreign && i == 1 {
					owner = foreign
				}
				c.rememberModule(&fetcher.Response{URL: u, Body: body, ContentType: "application/javascript", StatusCode: 200, Truncated: tc.truncated && i == 1}, task{url: u, documentURL: owner})
			}
			chunks := c.deferredWebpackChunks(key)
			if len(chunks) != tc.want {
				t.Fatalf("got %+v want %d", chunks, tc.want)
			}
			if tc.want > 0 && len(c.deferredWebpackChunks(key)) != 0 {
				t.Fatal("association parsed more than once")
			}
		})
	}
}

func TestDeferredWebpackHTMLSelection(t *testing.T) {
	opts := testNoProbeOptions()
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	base, _ := url.Parse("https://example.test/app/")
	c.frontier.AddSeed(base)
	for _, tc := range []struct {
		html string
		want int
	}{
		{`<script defer src="r.js"></script><script defer src="e.js"></script>`, 2},
		{`<script defer src="r.js"></script><script async src="e.js"></script>`, 0},
		{`<script defer src="r.js"></script><script>unknown()</script><script defer src="e.js"></script>`, 0},
		{`<script defer src="r.js"></script><script type="module" src="e.js"></script>`, 0},
		{`<script defer src="r.js"></script><script defer src="r.js"></script>`, 0},
		{`<template><script async src="ignored.js"></script></template><script defer src="r.js"></script><script defer src="e.js"></script><script type="application/json">{}</script>`, 2},
		{strings.Repeat(`<script defer src="r.js"></script>`, 33), 0},
	} {
		doc, err := html.Parse(bytes.NewBufferString(tc.html))
		if err != nil {
			t.Fatal(err)
		}
		if got := c.observedDeferredScripts(doc, base); len(got) != tc.want {
			t.Errorf("%s: got %v", tc.html, got)
		}
	}
}
