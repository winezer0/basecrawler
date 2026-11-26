package crawler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNextFlightPrefetchVariantsAreNotCrawlTargets(t *testing.T) {
	var rscRequests atomic.Int32
	var childRequests atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("_rsc") || r.Header.Get("Rsc") == "1" {
			rscRequests.Add(1)
			w.Header().Set("Content-Type", "text/x-component")
			fmt.Fprint(w, `0:{"href":"/from-rsc"}`)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Vary", "RSC, Next-Router-Segment-Prefetch")
		fmt.Fprint(w, `<html><body><script>self.__next_f.push([0]);</script><a href="/child?tab=guide">child</a></body></html>`)
	})
	mux.HandleFunc("/child", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("_rsc") || r.Header.Get("Rsc") == "1" {
			rscRequests.Add(1)
			w.Header().Set("Content-Type", "text/x-component")
			fmt.Fprint(w, `0:{"href":"/from-rsc"}`)
			return
		}
		childRequests.Add(1)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><body>child page</body></html>`)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.MaxDepth = 1
	opts.Timeout = 5 * time.Second
	var mu sync.Mutex
	var discoveries []Result
	opts.OnDiscovery = func(r Result) {
		mu.Lock()
		defer mu.Unlock()
		discoveries = append(discoveries, r)
	}
	c, err := New(opts)
	if err != nil {
		t.Fatalf("new crawler: %v", err)
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.Crawl(ctx, srv.URL+"/"); err != nil {
		t.Fatalf("crawl: %v", err)
	}

	if got := rscRequests.Load(); got != 0 {
		t.Errorf("sent %d speculative RSC requests; want none", got)
	}
	if got := childRequests.Load(); got != 1 {
		t.Errorf("ordinary frontend link fetched %d times; want once", got)
	}

	mu.Lock()
	defer mu.Unlock()
	childURL := srv.URL + "/child?tab=guide"
	foundLogicalLink := false
	for _, discovery := range discoveries {
		if discovery.URL == childURL && discovery.Source == "a" {
			foundLogicalLink = true
		}
		if strings.HasPrefix(discovery.Source, "next-rsc:") {
			t.Errorf("speculative protocol variant entered crawl discoveries: %+v", discovery)
		}
	}
	if !foundLogicalLink {
		t.Fatalf("logical anchor target %q was not discovered: %+v", childURL, discoveries)
	}
}

func TestNextFlightSharedNavigationDoesNotMultiplyRequests(t *testing.T) {
	const pages = 24
	var requests atomic.Int32
	var variants atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Query().Has("_rsc") {
			variants.Add(1)
		}
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Vary", "RSC, Next-Router-Segment-Prefetch")
		fmt.Fprint(w, `<script>self.__next_f.push([0]);</script>`)
		for i := 0; i < pages; i++ {
			fmt.Fprintf(w, `<a href="/page/%d">page</a>`, i)
		}
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	opts.MaxDepth = 0
	opts.MaxURLs = 0
	opts.MaxPagesPerHost = 0
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	start := time.Now()
	results, err := c.Crawl(ctx, srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	if got := requests.Load(); got != pages+1 {
		t.Errorf("requests = %d, want %d unique pages", got, pages+1)
	}
	if got := variants.Load(); got != 0 {
		t.Errorf("synthetic RSC requests = %d, want zero", got)
	}
	seen := make(map[string]bool)
	for _, result := range results {
		if result.StatusCode == http.StatusOK {
			seen[result.URL] = true
		}
	}
	for i := 0; i < pages; i++ {
		if !seen[fmt.Sprintf("%s/page/%d", srv.URL, i)] {
			t.Errorf("missing navigation target %d", i)
		}
	}
	t.Logf("pages=%d requests=%d synthetic_rsc=%d elapsed=%s", pages+1, requests.Load(), variants.Load(), time.Since(start))
}

func TestNextNavigationExecutionEntersCrawlerPipeline(t *testing.T) {
	var reached atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<script src="/assets/navigation.mjs"></script>`)
		case "/assets/navigation.mjs":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `import {useRouter} from "next/navigation";const value=["actual","slug"].join("-");useRouter().push({pathname:"/blog/[slug]",query:{slug:value}});`)
		case "/blog/actual-slug":
			reached.Store(true)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.MaxDepth = 3
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.Crawl(ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	if !reached.Load() {
		t.Fatal("executed Next router target was not fetched")
	}
}

func TestFlightTextAndFilenameDoNotSendRequests(t *testing.T) {
	var falseRequests, realRequests atomic.Int32
	model := `0:["$","div",null,{"children":[["$","code",null,{"children":"/code-example.js"}],["$","span",null,{"filename":"/filename-example.js"}],["$","a",null,{"href":"/real.js","children":"/real.js"}]]}]` + "\n"
	encoded, err := json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprintf(w, "<script>self.__next_f.push([1,%s])</script>", encoded)
		case "/real.js":
			realRequests.Add(1)
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, "const version=1;")
		case "/code-example.js", "/filename-example.js":
			falseRequests.Add(1)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.MaxDepth = 2
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.Crawl(ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	if falseRequests.Load() != 0 || realRequests.Load() != 1 {
		t.Fatalf("false requests=%d real requests=%d", falseRequests.Load(), realRequests.Load())
	}
}

func TestNextFlightFormActionDoesNotCreateGETRequest(t *testing.T) {
	model := `0:{"action":"/submit","method":"post"}` + "\n"
	encoded, err := json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	var getRequests atomic.Int32
	var childRequests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<html><body><form action="/submit" method="post"></form><a href="/child">child</a><script>self.__next_f.push([1,%s])</script></body></html>`, encoded)
		case "/submit":
			if r.Method == http.MethodGet {
				getRequests.Add(1)
			}
			w.WriteHeader(http.StatusMethodNotAllowed)
		case "/child":
			childRequests.Add(1)
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<html><body>child</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.MaxDepth, opts.Concurrency = 1, 1
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.Crawl(ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	if getRequests.Load() != 0 {
		t.Fatalf("RSC form action caused %d invalid GET requests", getRequests.Load())
	}
	if childRequests.Load() != 1 {
		t.Fatalf("ordinary GET link fetched %d times, want once", childRequests.Load())
	}
}

func TestExecutedRequestObjectFlightRoundTrip(t *testing.T) {
	var flights, children atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<script src="/runtime.mjs"></script>`)
		case "/runtime.mjs":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `export const routes=[];
const state=JSON.stringify(["",{children:["guide",{}]}]);
const headers=new Headers([["RSC","1"],["Next-Router-State-Tree",state],["Next-Url",location.pathname]]);
const target=new URL("/"+["guide","data"].join("-"),location.href);
target.searchParams.set("_rsc",["runtime","value"].join("-"));
fetch(new Request(target,{headers}));
function notInvoked(){fetch(new Request("/unreached?_rsc=example",{headers}));}`)
		case "/guide-data":
			if r.URL.RawQuery != "_rsc=runtime-value" || r.Header.Get("Rsc") != "1" || r.Header.Get("Next-Url") != "/" || r.Header.Get("Next-Router-State-Tree") != `["",{"children":["guide",{}]}]` {
				t.Errorf("wrong runtime request: %s headers=%v", r.URL, r.Header)
			}
			flights.Add(1)
			w.Header().Set("Content-Type", "text/x-component")
			fmt.Fprint(w, "0:{\"href\":\"/confirmed-child\"}\n")
		case "/confirmed-child":
			children.Add(1)
		case "/unreached":
			t.Error("unexecuted request was dispatched")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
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
	if _, err := c.Crawl(ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
	if flights.Load() != 1 || children.Load() != 1 {
		t.Fatalf("flight=%d child=%d", flights.Load(), children.Load())
	}
	t.Logf("flight=%d child=%d elapsed=%s", flights.Load(), children.Load(), time.Since(start))
}
