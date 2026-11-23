package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestTurbopackInlineBootstrapReplaysObservedChunks(t *testing.T) {
	for _, prefix := range []string{"/assets/", "/renamed-deployment/"} {
		t.Run(prefix, func(t *testing.T) {
			var flight, child, unreferenced atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				switch r.URL.Path {
				case "/":
					fmt.Fprintf(w, `<script src="%sentry.js"></script><script src="%sdependency.js"></script>
<script type="application/json">(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push({otherChunks:[],runtimeModuleIds:[100]});</script>
<script>(globalThis["TURBOPACK"]||(globalThis["TURBOPACK"]=[])).push({otherChunks:[%q,%q],runtimeModuleIds:[41]});</script>`, prefix, prefix, prefix+"entry.js", prefix+"dependency.js")
				case prefix + "entry.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push([document.currentScript,
41,c=>{const dependency=c.i(42);const target=new URL(dependency.path,location.href);target.searchParams.set("_rsc",["executed","token"].join("-"));fetch(new Request(target,{headers:new Headers([["RSC","1"],["Next-Url",location.pathname]])}));},
100,c=>{fetch("/"+location.pathname.slice(1)+"unreferenced");}]);`)
				case prefix + "dependency.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push([document.currentScript,42,c=>{const path="/"+["runtime","target"].join("-");c.s(["path",()=>path]);}]);`)
				case "/runtime-target":
					if r.Header.Get("Rsc") != "1" || r.Header.Get("Next-Url") != "/" || r.URL.RawQuery != "_rsc=executed-token" {
						t.Errorf("wrong protocol request: %s %v", r.URL, r.Header)
					}
					flight.Add(1)
					w.Header().Set("Content-Type", "text/x-component")
					fmt.Fprint(w, "0:{\"href\":\"/runtime-child\"}\n")
				case "/runtime-child":
					child.Add(1)
				case "/unreferenced":
					unreferenced.Add(1)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			opts.MaxDepth, opts.Concurrency = 4, 1
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			start := time.Now()
			if _, err := c.Crawl(ctx, srv.URL); err != nil {
				t.Fatal(err)
			}
			if flight.Load() != 1 || child.Load() != 1 || unreferenced.Load() != 0 {
				t.Fatalf("flight=%d child=%d unreferenced=%d", flight.Load(), child.Load(), unreferenced.Load())
			}
			t.Logf("flight=%d child=%d unreferenced=%d elapsed=%s", flight.Load(), child.Load(), unreferenced.Load(), time.Since(start))
		})
	}
}
