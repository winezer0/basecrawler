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

func TestResponseReplayRetainsVirtualWindowAcrossHTTPInputs(t *testing.T) {
	for _, maximum := range []time.Duration{40 * time.Second, 60 * time.Second} {
		t.Run(maximum.String(), func(t *testing.T) {
			var mu sync.Mutex
			counts := map[string]int{}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				counts[r.URL.String()]++
				mu.Unlock()
				switch r.URL.Path {
				case "/":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, `<script type="module" src="/entry.js"></script>`)
				case "/entry.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `export const routes=[];let n=0;function next(){fetch('/step?n='+ ++n).then(r=>r.json()).then(data=>{if(data.more)setTimeout(next,20000);else fetch('/'+['do','ne'].join(''))})}setTimeout(next,20000);`)
				case "/step":
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprintf(w, `{"more":%t}`, r.URL.Query().Get("n") != "3")
				case "/done":
					fmt.Fprint(w, "done")
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			opts.Concurrency, opts.MaxDepth = 1, 5
			opts.RouteExecWindow, opts.RouteExecMaxWindow = 30*time.Second, maximum
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			start := time.Now()
			if _, err = c.Crawl(ctx, srv.URL+"/"); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			complete := maximum == 60*time.Second
			if counts["/step?n=1"] != 1 || counts["/step?n=2"] != 1 || (counts["/step?n=3"] == 1) != complete || (counts["/done"] == 1) != complete || c.Completion().Complete != complete {
				t.Fatalf("window reset or finite continuation lost: counts=%v completion=%+v", counts, c.Completion())
			}
			if !complete && c.completionReasons["execution_virtual_window_deferred"] == 0 {
				t.Fatal("future work silently dropped")
			}
			t.Logf("maximum=%s elapsed=%s requests=%d", maximum, time.Since(start), c.Completion().RequestsAttempted)
		})
	}
}
