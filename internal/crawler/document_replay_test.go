package crawler

import (
	"bytes"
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
	"golang.org/x/net/html"
)

func TestHTMLModuleEntryCannotBypassDocumentCacheBudget(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://example.test/page")
	c.frontier.AddSeed(u)
	body := []byte(`<script type="module" src="/shared.mjs"></script>`)
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	c.moduleBytes = maxCachedModuleBytes - 1
	c.rememberHTMLModuleEntry(doc, &fetcher.Response{URL: u, Body: body, StatusCode: 200}, u, task{url: u})
	if len(c.modulePageEntries) != 0 || len(c.moduleDocumentEntries) != 0 || len(c.moduleBodies) != 0 {
		t.Fatal("uncached page acquired executable entry or document snapshot")
	}
	if c.moduleBytes != maxCachedModuleBytes-1 || c.completionReasons["module_cache_limit"] != 1 {
		t.Fatal("missing bounded cache accounting/diagnostic")
	}
}

func TestHTMLModuleEntryUsesOnlyActiveScopedModuleScripts(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://example.test/page")
	c.frontier.AddSeed(u)
	body := []byte(`<script type="module" src="/active.mjs"></script><script type="module" src="/active.mjs"></script><template><script type="module" src="/inert.mjs"></script></template><noscript><script type="module" src="/noscript.mjs"></script></noscript><script type="application/json" src="/data.json"></script><script src="/classic.js"></script><script type="module" src="https://other.invalid/external.mjs"></script>`)
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	c.rememberHTMLModuleEntry(doc, &fetcher.Response{URL: u, Body: body, StatusCode: 200}, u, task{url: u})
	key := u.String() + "#basecrawler-html-module-entry"
	if got := string(c.moduleBodies[key]); got != `import "https://example.test/active.mjs";` {
		t.Fatalf("unexpected executable imports: %s", got)
	}
	for _, name := range []string{"active.mjs", "inert.mjs"} {
		source := "https://example.test/" + name
		c.rememberModuleBody(source, []byte("export const routes=[];"), task{documentURL: u})
		if hasHTML := len(c.moduleExecOptions(source).DocumentHTML) > 0; hasHTML != (name == "active.mjs") {
			t.Fatalf("unexpected document promotion for %s: %v", name, hasHTML)
		}
	}
}

func TestHTMLModuleEntryDoesNotInventAsyncScriptOrder(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://example.test/page")
	c.frontier.AddSeed(u)
	body := []byte(`<script type="module" src="/ordered.mjs"></script><script type="module" async src="/async.mjs"></script><script async src="/classic-async.js"></script>`)
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	c.rememberHTMLModuleEntry(doc, &fetcher.Response{URL: u, Body: body, StatusCode: http.StatusOK}, u, task{url: u})

	key := u.String() + "#basecrawler-html-module-entry"
	if got := string(c.moduleBodies[key]); got != `import "https://example.test/ordered.mjs";` {
		t.Fatalf("async scripts were placed into the ordered entry: %s", got)
	}
	if got := c.completionReasons["execution_async_script_order_unobserved"]; got != 1 {
		t.Fatalf("async ordering gap count = %d, want 1", got)
	}
	for _, source := range []string{"https://example.test/async.mjs", "https://example.test/classic-async.js"} {
		if c.moduleDocumentScripts[u.String()][source] {
			t.Fatalf("async script %s was marked as an ordered document dependency", source)
		}
	}
}

func TestSharedHTMLModuleKeepsEachPageContext(t *testing.T) {
	for _, concurrency := range []int{1, 4} {
		t.Run(fmt.Sprint(concurrency), func(t *testing.T) {
			var mu sync.Mutex
			counts := map[string]int{}
			var invalid []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				counts[r.URL.Path]++
				mu.Unlock()
				switch r.URL.Path {
				case "/first", "/second":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprintf(w, `<main id="proof">%s</main><script type="module" src="/shared.js"></script>`, r.URL.Path[1:])
				case "/shared.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `export const routes=[];const page=location.pathname.slice(1);const proof=document.getElementById("proof");if(proof)fetch("/api/"+page,{headers:{"X-Page-Proof":proof.textContent}});`)
				case "/api/first", "/api/second":
					if r.Header.Get("X-Page-Proof") != r.URL.Path[len("/api/"):] {
						mu.Lock()
						invalid = append(invalid, r.URL.Path+":"+r.Header.Get("X-Page-Proof"))
						mu.Unlock()
						w.WriteHeader(http.StatusBadRequest)
					}
					fmt.Fprint(w, "ok")
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			opts.Concurrency, opts.MaxDepth = concurrency, 3
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			start := time.Now()
			if _, err := c.Crawl(ctx, server.URL+"/first", server.URL+"/second"); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			for _, path := range []string{"/first", "/second", "/shared.js", "/api/first", "/api/second"} {
				if counts[path] != 1 {
					t.Errorf("%s requests=%d; all=%v", path, counts[path], counts)
				}
			}
			if len(counts) != 5 || len(invalid) != 0 {
				t.Errorf("requests=%v invalid=%v", counts, invalid)
			}
			t.Logf("elapsed=%s requests=%v", time.Since(start), counts)
		})
	}
}

func TestSharedHTMLModuleResumesEachDocumentsOwnDependencies(t *testing.T) {
	var mu sync.Mutex
	counts := map[string]int{}
	var invalid []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		counts[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/one/page", "/two/page":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<base href="%s"><main id="proof">%s</main><script type="module" src="/assets/shared.mjs"></script>`, r.URL.Path, r.URL.Path[1:4])
		case "/assets/shared.mjs":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `import {endpoint} from "./data.mjs";const proof=document.getElementById("proof");if(proof){const headers={"X-Page-Proof":proof.textContent};fetch(new URL(endpoint,document.baseURI),{headers}).then(r=>r.json()).then(data=>fetch(new URL(data.next,document.baseURI),{headers}));}`)
		case "/assets/data.mjs":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `export const endpoint="input";`)
		case "/one/input", "/two/input", "/one/one-finished", "/two/two-finished":
			page := "one"
			if r.URL.Path[:5] == "/two/" {
				page = "two"
			}
			if r.Header.Get("X-Page-Proof") != page {
				mu.Lock()
				invalid = append(invalid, r.URL.Path+":"+r.Header.Get("X-Page-Proof"))
				mu.Unlock()
				w.WriteHeader(http.StatusBadRequest)
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"next":"%s-finished"}`, page)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.Concurrency, opts.MaxDepth = 4, 5
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	if _, err := c.Crawl(ctx, server.URL+"/two/page", server.URL+"/one/page"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, path := range []string{"/one/page", "/two/page", "/assets/shared.mjs", "/assets/data.mjs", "/one/input", "/two/input", "/one/one-finished", "/two/two-finished"} {
		if counts[path] != 1 {
			t.Errorf("%s requests=%d; all=%v", path, counts[path], counts)
		}
	}
	if len(counts) != 8 || len(invalid) != 0 {
		t.Errorf("requests=%v invalid=%v", counts, invalid)
	}
	t.Logf("elapsed=%s requests=%v", time.Since(start), counts)
}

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
					fmt.Fprint(w, `<main id="observed"><span class="left">runtime</span><span class="right">target</span></main><script src="entry.js"></script><script>globalThis.TURBOPACK=globalThis.TURBOPACK||[];TURBOPACK.push({otherChunks:["./entry.js"],runtimeModuleIds:[1]});</script><script>globalThis.__observedHTMLScriptExecuted=true;</script>`)
				case prefix + "entry.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push(["entry.js",1,c=>{setTimeout(()=>Promise.resolve().then(()=>setTimeout(()=>{if(!globalThis.__observedHTMLScriptExecuted)throw Error("observed classic script was omitted");const root=document.getElementById("observed");if(!root||root.ownerDocument!==document)throw Error("missing snapshot");const name=root.querySelector(".left").textContent+"-"+root.querySelector(".right").textContent;fetch(new URL(name,document.baseURI));},0)),0);}]);`)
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

func TestUnsupportedFlowDoesNotSendInventedTarget(t *testing.T) {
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
			if len(counts) != 3 || counts[prefix+"visible-callback"] != 0 {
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
