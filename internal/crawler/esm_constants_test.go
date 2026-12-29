package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/fetcher"
)

func TestESMConstantRequestsPreserveSourceAndUnknownBoundaries(t *testing.T) {
	var mu sync.Mutex
	observed := map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		observed[r.URL.RequestURI()] = r.Referer()
		mu.Unlock()
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script type="module" src="/assets/entry.js"></script>`)
			return
		}
		w.Header().Set("Content-Type", "application/javascript")
		switch r.URL.Path {
		case "/assets/entry.js":
			fmt.Fprint(w, `import {tag} from './bridge.js';import {value} from './unknown.js';fetch('/api/known?source='+tag);fetch('/api/unknown?source='+value);`)
		case "/assets/bridge.js":
			fmt.Fprint(w, `export {tag} from './shared.js'`)
		case "/assets/shared.js":
			fmt.Fprint(w, `export const tag='shared'`)
		case "/assets/unknown.js":
			fmt.Fprint(w, `export let value='unsafe'`)
		default:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{}`)
		}
	}))
	defer server.Close()
	opts := testNoProbeOptions()
	opts.Concurrency = 1
	opts.MaxDepth = 4
	opts.MaxURLs = 30
	opts.RouteExec = false
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err = c.Crawl(context.Background(), server.URL+"/"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if observed["/api/known?source=shared"] != server.URL+"/assets/entry.js" {
		t.Fatalf("wrong source or missing request: %v", observed)
	}
	for path := range observed {
		if path == "/api/unknown?source=unsafe" || path == "/api/unknown?source=EXPR" {
			t.Fatalf("unknown request sent: %s", path)
		}
	}
}

func TestESMSharedScriptUsesEachObservedDocument(t *testing.T) {
	for _, baseTag := range []bool{false, true} {
		t.Run(fmt.Sprint(baseTag), func(t *testing.T) {
			var mu sync.Mutex
			seen := map[string]int{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				seen[r.URL.RequestURI()]++
				mu.Unlock()
				switch r.URL.Path {
				case "/":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, `<a href="/one/">one</a><a href="/two/">two</a>`)
				case "/one/", "/two/":
					w.Header().Set("Content-Type", "text/html")
					if baseTag {
						fmt.Fprintf(w, `<base href="%sbase/">`, r.URL.Path)
					}
					fmt.Fprint(w, `<script type="module" src="/shared/entry.js"></script>`)
				case "/shared/entry.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `import {tag} from './value.js';fetch('./api?source='+tag)`)
				case "/shared/value.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `export const tag='shared'`)
				default:
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{}`)
				}
			}))
			defer server.Close()
			opts := testNoProbeOptions()
			opts.RouteExec = false
			opts.MaxDepth = 5
			opts.MaxURLs = 30
			opts.Concurrency = 1
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if _, err = c.Crawl(context.Background(), server.URL+"/"); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			for _, prefix := range []string{"/one/", "/two/"} {
				if baseTag {
					prefix += "base/"
				}
				if seen[prefix+"api?source=shared"] != 1 {
					t.Fatalf("missing page context: %v", seen)
				}
			}
			if seen["/shared/api?source=shared"] != 0 || seen["/shared/entry.js"] != 1 {
				t.Fatalf("wrong base or duplicate script fetch: %v", seen)
			}
		})
	}
}

func TestESMCachedAnalysisReplaysForLateDocumentAndCapsContexts(t *testing.T) {
	opts := testNoProbeOptions()
	opts.RouteExec = false
	opts.MaxDepth = 5
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	entry, _ := url.Parse("https://site.test/shared/entry.js")
	value, _ := url.Parse("https://site.test/shared/value.js")
	one, _ := url.Parse("https://site.test/one/")
	two, _ := url.Parse("https://site.test/two/")
	c.frontier.AddSeed(one)
	c.esmConstantTasks(&fetcher.Response{URL: entry, StatusCode: 200, ContentType: "application/javascript", Body: []byte(`import {tag} from './value.js';fetch('./api?source='+tag)`)}, task{documentURL: one}, []base.Request{{Raw: "./api?source=EXPR", Evidence: "request-call", Confidence: "template"}})
	first := c.esmConstantTasks(&fetcher.Response{URL: value, StatusCode: 200, ContentType: "application/javascript", Body: []byte(`export const tag='shared'`)}, task{documentURL: one}, nil)
	if len(first) != 1 || first[0].url.String() != "https://site.test/one/api?source=shared" {
		t.Fatalf("first context: %+v", first)
	}
	late := c.esmPageRequestTasks([]base.Request{{Raw: entry.String(), Kind: "chunk"}}, two, two, two, 0)
	if len(late) != 1 || late[0].url.String() != "https://site.test/two/api?source=shared" || late[0].documentURL != two {
		t.Fatalf("late context: %+v", late)
	}
	state := c.esmConstants
	for i := 0; i < 16; i++ {
		page, _ := url.Parse(fmt.Sprintf("https://site.test/page-%d/", i))
		c.rememberESMContext(state, entry.String(), task{documentURL: page, documentHTML: make([]byte, 1024)})
	}
	if len(state.contexts[entry.String()]) != 8 || len(state.modules) != 2 {
		t.Fatal("context budget or shared body failed")
	}
	for _, context := range state.contexts[entry.String()] {
		if len(context.documentHTML) != 0 {
			t.Fatal("page HTML retained")
		}
	}
}

func TestESMConstantResourceAccounting(t *testing.T) {
	for round := 0; round < 3; round++ {
		opts := testNoProbeOptions()
		c, err := New(opts)
		if err != nil {
			t.Fatal(err)
		}
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		started := time.Now()
		for i := 0; i < 16; i++ {
			u, _ := url.Parse(fmt.Sprintf("https://site.test/shared-%d.js", i))
			body := []byte("export const tag='shared';" + strings.Repeat(" ", 1024))
			c.esmConstantTasks(&fetcher.Response{URL: u, StatusCode: 200, ContentType: "application/javascript", Body: body}, task{}, nil)
		}
		elapsed := time.Since(started)
		runtime.GC()
		runtime.ReadMemStats(&after)
		if c.esmConstants == nil || len(c.esmConstants.modules) != 16 || c.esmConstants.bytes > 2<<20 || c.esmConstants.summaryBytes > 256<<10 {
			t.Fatal("accounting mismatch")
		}
		t.Logf("round=%d modules=%d retained_source_bytes=%d retained_summary_bytes=%d elapsed=%s heap_after_gc_delta=%d total_alloc_delta=%d", round+1, len(c.esmConstants.modules), c.esmConstants.bytes, c.esmConstants.summaryBytes, elapsed, int64(after.HeapAlloc)-int64(before.HeapAlloc), after.TotalAlloc-before.TotalAlloc)
		runtime.KeepAlive(c)
		c.Close()
	}
}

func TestESMConstantCycleAndBudgets(t *testing.T) {
	a, _ := url.Parse("https://site.test/a.js")
	b, _ := url.Parse("https://site.test/b.js")
	s := &esmConstantState{modules: map[string]*esmConstantModule{
		a.String(): {url: a, dependencies: []string{"./b.js"}, exports: map[string]string{"tag": "a"}},
		b.String(): {url: b, dependencies: []string{"./a.js"}, exports: map[string]string{"tag": "b"}},
	}}
	if len(s.imports(s.modules[a.String()])) != 0 {
		t.Fatal("cycle propagated")
	}
	opts := testNoProbeOptions()
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	body := []byte("export const tag='ok';" + strings.Repeat(" ", 2<<20))
	tasks := c.esmConstantTasks(&fetcher.Response{URL: a, StatusCode: 200, ContentType: "application/javascript", Body: body}, task{}, nil)
	if len(tasks) != 0 || len(c.esmConstants.modules) != 0 || c.esmConstants.bytes != 0 {
		t.Fatal("source budget bypass")
	}
}
