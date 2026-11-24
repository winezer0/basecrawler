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

func TestObservedSVGGuardSendsComputedTargetOnce(t *testing.T) {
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
					fmt.Fprint(w, `<svg id="root" class="original" data-label="verified"><path id="path"></path></svg><script src="entry.js"></script><script>globalThis.TURBOPACK=[];TURBOPACK.push({otherChunks:["./entry.js"],runtimeModuleIds:[1]});</script>`)
				case prefix + "entry.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `TURBOPACK.push(["entry.js",1,c=>{const root=document.getElementById('root'),path=document.getElementById('path');function guard(value){return value instanceof HTMLElement||value instanceof SVGElement;}if(guard(null)||!guard(root)||root instanceof HTMLElement||path.ownerSVGElement!==root)throw Error('SVG guard');root.classList.add('active');if(root.className.baseVal!=='original active')throw Error('SVG class');fetch(new URL(root.getAttribute('data-label')+'-'+path.localName,document.baseURI));}]);`)
				case prefix + "verified-path":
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
			crawler, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer crawler.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			started := time.Now()
			if _, err = crawler.Crawl(ctx, server.URL+prefix); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(counts) != 3 || counts[prefix+"verified-path"] != 1 {
				t.Fatalf("requests=%v", counts)
			}
			for path, count := range counts {
				if count != 1 {
					t.Errorf("duplicate request %s=%d", path, count)
				}
			}
			t.Logf("requests=%d elapsed=%s", len(counts), time.Since(started))
		})
	}
}
