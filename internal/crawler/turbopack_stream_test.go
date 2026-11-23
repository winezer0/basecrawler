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

func TestTurbopackObservedFlightBytesReachRuntimeStream(t *testing.T) {
	var requests atomic.Int32
	var executed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<script src="/entry.js"></script>
<script>(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push({otherChunks:["/entry.js"],runtimeModuleIds:[1]});</script>
<script>(self.__next_f=self.__next_f||[]).push([0]);</script>
<script>self.__next_f.push([1,"0:{\"href\":\"/stream-confirmed\"}\n"]);</script>`)
		case "/entry.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push([document.currentScript,1,c=>{
const stream=new ReadableStream({start(controller){for(const frame of self.__next_f){if(frame[0]===1)controller.enqueue(new TextEncoder().encode(frame[1]));}controller.close();}});
const reader=stream.getReader();reader.read().then(result=>{const text=new TextDecoder().decode(result.value);const model=JSON.parse(text.slice(text.indexOf(":")+1));reader.releaseLock();fetch(model.href);});
}]);`)
		case "/stream-confirmed":
			requests.Add(1)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.MaxDepth, opts.Concurrency = 4, 1
	opts.OnDiscovery = func(r Result) {
		if r.URL == srv.URL+"/stream-confirmed" && r.Source == "js-exec:request" {
			executed.Store(true)
		}
	}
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
	if requests.Load() != 1 || !executed.Load() {
		t.Fatalf("requests=%d executed=%v", requests.Load(), executed.Load())
	}
	t.Logf("observed_stream_requests=%d elapsed=%s", requests.Load(), time.Since(start))
}
