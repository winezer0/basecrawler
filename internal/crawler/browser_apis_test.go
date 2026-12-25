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

func TestBrowserAPIsEndToEnd(t *testing.T) {
	var mu sync.Mutex
	calls := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script type="module" src="/main.js"></script>`)
		case "/main.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `const bytes=new Uint8Array(16);if(crypto.getRandomValues(bytes)!==bytes)throw Error("identity");const node=document.createElementNS("http://www.w3.org/2000/svg","use");document.body.appendChild(node);node.setAttributeNS("urn:test","x:href","/api/"+["browser","ready"].join("-"));node.addEventListener("click",()=>fetch(node.getAttributeNS("urn:test","href")));node.dispatchEvent(new Event("click"));`)
		case "/api/browser-ready":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{}`)
		default:
			t.Errorf("unexpected request: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	opts.Concurrency = 1
	opts.MaxURLs = 10
	opts.MaxDepth = 2
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err = c.Crawl(ctx, server.URL+"/"); err != nil {
		t.Fatal(err)
	}
	if calls["/api/browser-ready"] != 1 {
		t.Fatalf("runtime discovery failed: %v %+v", calls, c.Completion())
	}
}
