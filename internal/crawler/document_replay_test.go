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
