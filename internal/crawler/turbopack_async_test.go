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

func TestTurbopackAsyncChunkDownloadResumesObservedLoader(t *testing.T) {
	for _, prefix := range []string{"/assets/", "/another/deployment/"} {
		t.Run(prefix, func(t *testing.T) {
			var mu sync.Mutex
			counts := map[string]int{}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				counts[r.URL.Path]++
				mu.Unlock()
				switch r.URL.Path {
				case "/":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprintf(w, `<script src="%sruntime.js"></script><script src="%sentry.js"></script><script>(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push({otherChunks:[%q],runtimeModuleIds:[1]});</script>`, prefix, prefix, prefix+"entry.js")
				case prefix + "runtime.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprintf(w, `function registerChunk(){};let base="string"==typeof TURBOPACK_CHUNK_BASE_PATH?TURBOPACK_CHUNK_BASE_PATH:%q;`, prefix)
				case prefix + "entry.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push([document.currentScript,1,c=>{c.A(2).then(module=>module.run());},2,c=>{c.v(importModule=>c.l("static/chunks/selected.js").then(()=>importModule(3)));},9,c=>{fetch("/"+["unselected","module"].join("-"));}]);`)
				case prefix + "static/chunks/selected.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `TURBOPACK.push([document.currentScript,3,c=>{const run=()=>fetch("/"+["async","target"].join("-"),{headers:{"X-Loader-Proof":["executed","module"].join("-")}});c.s(["run",()=>run]);}]);`)
				case "/async-target":
					if r.Header.Get("X-Loader-Proof") != "executed-module" {
						t.Errorf("missing actual execution header: %v", r.Header)
					}
					w.Header().Set("Content-Type", "text/plain")
					fmt.Fprint(w, "ok")
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			opts.MaxDepth, opts.Concurrency = 5, 1
			crawler, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer crawler.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			started := time.Now()
			if _, err := crawler.Crawl(ctx, srv.URL); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			for _, path := range []string{"/", prefix + "runtime.js", prefix + "entry.js", prefix + "static/chunks/selected.js", "/async-target"} {
				if counts[path] != 1 {
					t.Errorf("%s requests=%d, want 1; all=%v", path, counts[path], counts)
				}
			}
			if len(counts) != 5 {
				t.Errorf("unexpected requests: %v", counts)
			}
			t.Logf("elapsed=%s requests=%v", time.Since(started), counts)
		})
	}
}
