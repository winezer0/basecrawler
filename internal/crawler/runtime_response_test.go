package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/winezer0/basecrawler/fetcher"
	"github.com/winezer0/basecrawler/internal/routeexec"
	"golang.org/x/image/font/gofont/goregular"
)

func TestObservedBootstrapUsesActualHTTPResponse(t *testing.T) {
	for _, prefix := range []string{"/application/", "/moved/"} {
		t.Run(prefix, func(t *testing.T) {
			var mu sync.Mutex
			counts := map[string]int{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				counts[r.URL.Path]++
				mu.Unlock()
				switch r.URL.Path {
				case prefix:
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, `<main></main><script src="entry.js"></script><script>globalThis.TURBOPACK=[];TURBOPACK.push({otherChunks:["./entry.js"],runtimeModuleIds:[1]});</script>`)
				case prefix + "entry.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `TURBOPACK.push(["entry.js",1,c=>{fetch(new URL('input',document.baseURI),{headers:{'x-stage':'real'}}).then(response=>response.json()).then(data=>fetch(new URL(data.parts.join('-'),document.baseURI)));}]);`)
				case prefix + "input":
					if r.Header.Get("x-stage") != "real" {
						t.Error("authored header lost")
					}
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{"parts":["computed","from","response"]}`)
				case prefix + "computed-from-response":
					fmt.Fprint(w, "done")
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots = false
			opts.FollowSitemap = false
			opts.FollowLLMS = false
			opts.Concurrency = 1
			opts.MaxDepth = 5
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			start := time.Now()
			if _, err = c.Crawl(ctx, server.URL+prefix); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if counts[prefix+"computed-from-response"] != 1 || len(counts) != 4 {
				t.Fatalf("requests=%v", counts)
			}
			for path, count := range counts {
				if count != 1 {
					t.Errorf("duplicate %s=%d", path, count)
				}
			}
			t.Logf("requests=%d elapsed=%s", len(counts), time.Since(start))
		})
	}
}

func TestRuntimeResponseCacheSeparatesDocumentAndHeaders(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	page, _ := url.Parse("https://example.test/first")
	other, _ := url.Parse("https://example.test/second")
	endpoint, _ := url.Parse("https://example.test/data")
	c.opts.RouteExec = true
	c.rememberRuntimeResponse(&fetcher.Response{URL: endpoint, StatusCode: 200, Body: []byte("actual")}, task{url: endpoint, documentURL: page, method: "GET", headers: map[string]string{"Rsc": "1"}})
	c.moduleTasks = map[string]task{"first": {documentURL: page}, "second": {documentURL: other}}
	first := c.moduleExecOptions("first")
	second := c.moduleExecOptions("second")
	if len(first.HTTPResponses) != 1 || len(second.HTTPResponses) != 0 {
		t.Fatal("response crossed document context")
	}
	if _, ok := first.HTTPResponses[routeexec.ResponseKey("GET", endpoint.String(), map[string]string{"rsc": "1"})]; !ok {
		t.Fatal("header case changed response identity")
	}
	if _, ok := first.HTTPResponses[routeexec.ResponseKey("GET", endpoint.String(), nil)]; ok {
		t.Fatal("RSC response used as ordinary GET")
	}
	c.rememberRuntimeResponse(&fetcher.Response{URL: endpoint, StatusCode: 200, Body: []byte("partial"), Truncated: true}, task{url: endpoint, documentURL: other, method: "GET"})
	if len(c.moduleExecOptions("second").HTTPResponses) != 0 {
		t.Fatal("partial response cached")
	}
	c.runtimeResponseBytes = 32 << 20
	c.rememberRuntimeResponse(&fetcher.Response{URL: endpoint, StatusCode: 200, Body: []byte("over budget")}, task{url: endpoint, documentURL: other, method: "GET"})
	if len(c.moduleExecOptions("second").HTTPResponses) != 0 {
		t.Fatal("response cache limit bypassed")
	}
}

func TestObservedFontDownloadResumesLayout(t *testing.T) {
	var mu sync.Mutex
	counts := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		counts[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<style>@font-face{font-family:Observed;src:url('/font.ttf')}body{margin:0}#target{font-family:Observed;font-kerning:none;font-variant-ligatures:none;line-height:20px}</style><div id="target">Actual font</div><script src="entry.js"></script><script>globalThis.TURBOPACK=[];TURBOPACK.push({otherChunks:["./entry.js"],runtimeModuleIds:[1]});</script>`)
		case "/entry.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `TURBOPACK.push(["entry.js",1,c=>{if(document.getElementById('target').getBoundingClientRect().height===20)fetch('/'+['mea','sured'].join(''));}]);`)
		case "/font.ttf":
			w.Header().Set("Content-Type", "font/ttf")
			w.Write(goregular.TTF)
		case "/measured":
			fmt.Fprint(w, "done")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	opts.Concurrency = 1
	opts.MaxDepth = 5
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err = c.Crawl(ctx, server.URL); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if counts["/measured"] != 1 || len(counts) != 4 {
		t.Fatalf("requests=%v pending=%v completion=%v waits=%v", counts, c.modulePendingErrors, c.completionReasons, c.runtimeResponseWaiting)
	}
	for path, count := range counts {
		if count != 1 {
			t.Errorf("duplicate %s=%d", path, count)
		}
	}
	if c.completionReasons["execution_pending_input"] > 0 || c.completionReasons["execution_dependency_unavailable"] > 0 {
		t.Fatalf("resolved dependency left failure: %v", c.completionReasons)
	}
	t.Logf("requests=%d elapsed=%s", len(counts), time.Since(start))
}
