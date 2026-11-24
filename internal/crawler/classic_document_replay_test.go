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

func TestClassicDocumentPatchAndResponseResumeReachComputedTarget(t *testing.T) {
	for _, prefix := range []string{"/streamed/", "/relocated/"} {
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
					fmt.Fprint(w, `<main id="target"></main><div id="payload" hidden><span>stream</span><span>confirmed</span></div><template><script>globalThis.inertExecuted=true;</script></template><noscript><script>globalThis.inertExecuted=true;</script></noscript><script>requestAnimationFrame(()=>{const target=document.getElementById("target"),payload=document.getElementById("payload");while(payload.firstChild)target.appendChild(payload.firstChild);target.setAttribute("data-ready","yes");});</script><script src="entry.js"></script><script>globalThis.TURBOPACK=[];TURBOPACK.push({otherChunks:["./entry.js"],runtimeModuleIds:[1]});</script>`)
				case prefix + "entry.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `TURBOPACK.push(["entry.js",1,c=>{requestAnimationFrame(()=>{if(globalThis.inertExecuted)throw Error("inert script executed");const target=document.getElementById("target");if(target.getAttribute("data-ready")!=="yes")throw Error("DOM patch missing");fetch(new URL("input",document.baseURI),{headers:{"x-proof":"patched"}}).then(r=>r.json()).then(data=>fetch(new URL([...target.children.map(n=>n.textContent),data.suffix].join("-"),document.baseURI)));});}]);`)
				case prefix + "input":
					if r.Header.Get("x-proof") != "patched" {
						t.Error("request context lost")
					}
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{"suffix":"response"}`)
				case prefix + "stream-confirmed-response":
					fmt.Fprint(w, "done")
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			opts.Concurrency, opts.MaxDepth = 1, 5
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
			if len(counts) != 4 || counts[prefix+"stream-confirmed-response"] != 1 {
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
