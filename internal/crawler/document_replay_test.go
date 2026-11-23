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

	"github.com/winezer0/basecrawler/internal/routeexec"
)

func TestObservedBootstrapUsesItsOwnDocumentSnapshot(t *testing.T) {
	for _, prefix := range []string{"/app/", "/other-deployment/"} {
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
					fmt.Fprint(w, `<main id="observed"><span class="left">runtime</span><span class="right">target</span></main><script src="entry.js"></script><script>globalThis.TURBOPACK=globalThis.TURBOPACK||[];TURBOPACK.push({otherChunks:["./entry.js"],runtimeModuleIds:[1]});</script><script>globalThis.__unselectedHTMLScriptExecuted=true;</script>`)
				case prefix + "entry.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push(["entry.js",1,c=>{setTimeout(()=>Promise.resolve().then(()=>setTimeout(()=>{if(globalThis.__unselectedHTMLScriptExecuted)throw Error("snapshot executed unselected script");const root=document.getElementById("observed");if(!root||root.ownerDocument!==document)throw Error("missing snapshot");const name=root.querySelector(".left").textContent+"-"+root.querySelector(".right").textContent;fetch(new URL(name,document.baseURI));},0)),0);}]);`)
				case prefix + "runtime-target":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, "<p>Reached actual computed target</p>")
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			opts.Concurrency, opts.MaxDepth = 1, 3
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			start := time.Now()
			if _, err := c.Crawl(ctx, server.URL+prefix); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if counts[prefix+"runtime-target"] != 1 || len(counts) != 3 {
				t.Fatalf("requests=%v", counts)
			}
			for path, count := range counts {
				if count != 1 {
					t.Errorf("duplicate request %s=%d", path, count)
				}
			}
			key := server.URL + prefix + "#basecrawler-turbopack-bootstrap"
			options := c.moduleExecOptions(key)
			if len(options.DocumentHTML) == 0 {
				t.Fatal("bootstrap lost its observed HTML")
			}
			for key, task := range c.moduleTasks {
				if key != server.URL+prefix+"#basecrawler-turbopack-bootstrap" && len(task.documentHTML) > 0 {
					t.Errorf("snapshot duplicated in child task %s", key)
				}
			}
			t.Logf("requests=%d elapsed=%s", len(counts), time.Since(start))
		})
	}
}

func TestDocumentSnapshotSharesModuleCacheBudget(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.moduleBytes = maxCachedModuleBytes - 8
	c.rememberModuleBody("https://example.test/#bootstrap", []byte("boot"), task{documentHTML: []byte("<main>actual HTML</main>")})
	if len(c.moduleBodies) != 0 || c.moduleBytes != maxCachedModuleBytes-8 {
		t.Fatal("document bytes bypassed module cache bound")
	}
	if c.completionReasons["module_cache_limit"] != 1 {
		t.Fatal("missing document cache limit diagnostic")
	}
}

func TestObservedBootstrapComputesStylesAndSendsOnce(t *testing.T) {
	for _, prefix := range []string{"/styled/", "/another/"} {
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
					fmt.Fprint(w, `<link rel="stylesheet" href="theme"><main id="box" class="chosen"></main><script src="entry.js"></script><script>globalThis.TURBOPACK=[];TURBOPACK.push({otherChunks:["./entry.js"],runtimeModuleIds:[1]});</script>`)
				case prefix + "theme":
					w.Header().Set("Content-Type", "text/css")
					fmt.Fprint(w, `.chosen{--motion:computed 100ms both;animation:var(--motion)}`)
				case prefix + "entry.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `TURBOPACK.push(["entry.js",1,c=>{setTimeout(()=>{const style=getComputedStyle(document.getElementById("box"));fetch(new URL(style.animationName+"-"+style.animationFillMode,document.baseURI));},0);}]);`)
				case prefix + "computed-both":
					fmt.Fprint(w, "ok")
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
			opts.MaxDepth = 3
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			start := time.Now()
			if _, err := c.Crawl(ctx, server.URL+prefix); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(counts) != 4 || counts[prefix+"computed-both"] != 1 {
				t.Fatalf("requests=%v", counts)
			}
			for path, count := range counts {
				if count != 1 {
					t.Errorf("duplicate %s=%d", path, count)
				}
			}
			options := c.moduleExecOptions(server.URL + prefix + "#basecrawler-turbopack-bootstrap")
			if len(options.Stylesheets) != 1 || options.Modules[server.URL+prefix+"theme"] != nil {
				t.Fatal("stylesheet treated as JavaScript")
			}
			t.Logf("requests=%d elapsed=%s", len(counts), time.Since(start))
		})
	}
}

func TestSharedScriptReplaysAgainstEachPagesOwnHTML(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	shared := "https://example.test/shared.js"
	c.rememberModuleBody(shared, []byte(`globalThis.TURBOPACK.push(["shared.js",1,c=>{fetch("/"+document.getElementById("value").textContent);}]);`), task{})
	bootstrap := []byte(`globalThis.TURBOPACK=[];TURBOPACK.push({otherChunks:["/shared.js"],runtimeModuleIds:[1]});`)
	for _, page := range []string{"first", "second"} {
		u, _ := url.Parse("https://example.test/" + page)
		key := u.String() + "#bootstrap"
		c.rememberModuleBody(key, bootstrap, task{documentURL: u, documentHTML: []byte(`<main id="value">` + page + `</main>`)})
	}
	for _, page := range []string{"first", "second"} {
		got, err := routeexec.ExtractByExec(bootstrap, c.moduleExecOptions("https://example.test/"+page+"#bootstrap"))
		if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/"+page {
			t.Fatalf("page=%s requests=%+v err=%v", page, got.Requests, err)
		}
	}
}

func TestObservedBootstrapIntersectionScrollSendsOnce(t *testing.T) {
	for _, prefix := range []string{"/observed-scroll/", "/relocated-scroll/"} {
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
					fmt.Fprint(w, `<link rel="stylesheet" href="theme"><main id="box" class="chosen" data-left="visible" data-right="callback"></main><script src="entry.js"></script><script>globalThis.TURBOPACK=[];TURBOPACK.push({otherChunks:["./entry.js"],runtimeModuleIds:[1]});</script>`)
				case prefix + "theme":
					w.Header().Set("Content-Type", "text/css")
					fmt.Fprint(w, `.chosen{position:absolute;left:0px;top:1800px;width:100px;height:100px}`)
				case prefix + "entry.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `TURBOPACK.push(["entry.js",1,c=>{const node=document.getElementById("box");const observer=new IntersectionObserver(entries=>{for(const entry of entries)if(entry.isIntersecting){observer.disconnect();fetch(new URL(node.getAttribute("data-left")+"-"+node.getAttribute("data-right"),document.baseURI));}});observer.observe(node);observer.observe(node);}]);`)
				case prefix + "visible-callback":
					fmt.Fprint(w, "ok")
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
			opts.MaxDepth = 3
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			start := time.Now()
			if _, err := c.Crawl(ctx, server.URL+prefix); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(counts) != 4 || counts[prefix+"visible-callback"] != 1 {
				t.Fatalf("requests=%v", counts)
			}
			for path, count := range counts {
				if count != 1 {
					t.Errorf("duplicate %s=%d", path, count)
				}
			}
			options := c.moduleExecOptions(server.URL + prefix + "#basecrawler-turbopack-bootstrap")
			if len(options.Stylesheets) != 1 || options.Modules[server.URL+prefix+"theme"] != nil {
				t.Fatal("stylesheet treated as JavaScript")
			}
			t.Logf("requests=%d elapsed=%s", len(counts), time.Since(start))
		})
	}
}

func TestObservedBootstrapFlowScrollSendsOnce(t *testing.T) {
	for _, prefix := range []string{"/flow-scroll/", "/relocated-flow/"} {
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
					fmt.Fprint(w, `<link rel="stylesheet" href="theme"><div style="height:1800px"></div><main id="box" class="chosen" data-left="visible" data-right="callback"></main><script src="entry.js"></script><script>globalThis.TURBOPACK=[];TURBOPACK.push({otherChunks:["./entry.js"],runtimeModuleIds:[1]});</script>`)
				case prefix + "theme":
					w.Header().Set("Content-Type", "text/css")
					fmt.Fprint(w, `body{margin:0}.chosen{width:100px;height:100px}`)
				case prefix + "entry.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `TURBOPACK.push(["entry.js",1,c=>{const node=document.getElementById("box");const observer=new IntersectionObserver(entries=>{for(const entry of entries)if(entry.isIntersecting){observer.disconnect();fetch(new URL(node.getAttribute("data-left")+"-"+node.getAttribute("data-right"),document.baseURI));}});observer.observe(node);observer.observe(node);}]);`)
				case prefix + "visible-callback":
					fmt.Fprint(w, "ok")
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
			opts.MaxDepth = 3
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			start := time.Now()
			if _, err := c.Crawl(ctx, server.URL+prefix); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(counts) != 4 || counts[prefix+"visible-callback"] != 1 {
				t.Fatalf("requests=%v", counts)
			}
			for path, count := range counts {
				if count != 1 {
					t.Errorf("duplicate %s=%d", path, count)
				}
			}
			options := c.moduleExecOptions(server.URL + prefix + "#basecrawler-turbopack-bootstrap")
			if len(options.Stylesheets) != 1 || options.Modules[server.URL+prefix+"theme"] != nil {
				t.Fatal("stylesheet treated as JavaScript")
			}
			t.Logf("requests=%d elapsed=%s", len(counts), time.Since(start))
		})
	}
}
