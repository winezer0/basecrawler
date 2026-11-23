package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	parse2 "github.com/winezer0/basecrawler/parse"
)

func TestResourceGraphDoesNotHoldNextPageLayer(t *testing.T) {
	for _, prefix := range []string{"/alpha", "/unrelated"} {
		seen := map[string]bool{}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen[r.URL.Path] = true
			w.Header().Set("Content-Type", "text/html")
			switch r.URL.Path {
			case "/":
				fmt.Fprintf(w, `<a href="%s/parent">parent</a>`, prefix)
				for i := 0; i < 60; i++ {
					fmt.Fprintf(w, `<script src="/assets/%d.js"></script>`, i)
				}
			case prefix + "/parent":
				fmt.Fprintf(w, `<a href="%s/child">child</a>`, prefix)
			default:
				if strings.HasSuffix(r.URL.Path, ".js") {
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `export const value=1;`)
				}
			}
		}))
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
		_, err = c.Crawl(context.Background(), srv.URL)
		c.Close()
		srv.Close()
		if err != nil || !seen[prefix+"/child"] || len(seen) > 10 || !seen["/assets/0.js"] {
			t.Fatalf("%v %v", err, seen)
		}
		if len(c.Completion().Unvisited) == 0 {
			t.Fatal("pending budget evidence missing")
		}
		for _, p := range c.Completion().Unvisited {
			if seen[strings.TrimPrefix(p.URL, srv.URL)] || p.Reason != "url_limit" {
				t.Fatalf("bad pending %+v", p)
			}
		}
	}
}

func TestCrawlerSendsFlightHeadersAndParsesResponse(t *testing.T) {
	flight, ordinary, model := false, false, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<script>self.__next_f.push([0]);</script><a href="/learn">learn</a>`)
		case "/learn":
			if r.Header.Get("Rsc") == "1" {
				flight = true
				if r.Header.Get("Next-Router-Prefetch") != "1" || r.Header.Get("Next-Url") != "/" {
					t.Error("missing protocol context")
				}
				w.Header().Set("Content-Type", "text/x-component")
				fmt.Fprint(w, "0:{\"href\":\"/from-flight\"}\n")
			} else {
				ordinary = true
			}
		case "/from-flight":
			model = true
		}
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	opts.Concurrency = 1
	opts.MaxDepth = 2
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err = c.Crawl(context.Background(), srv.URL)
	if err != nil || !flight || !ordinary || !model {
		t.Fatalf("%v flight=%v html=%v model=%v", err, flight, ordinary, model)
	}
}

func TestCrawlerDerivesPageSegmentFromServerTree(t *testing.T) {
	segmentSeen := false
	segmentRequests := 0
	siblingRequests := map[string]bool{}
	siblingRequestsAtSegment := -1
	siblingRequestsAtLastSegment := -1
	treeRequestsAtFirst := -1
	const siblingCount = 20
	var discoveries []Result
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Rsc") != "1" && strings.HasPrefix(r.URL.Path, "/guide/sibling-") {
			siblingRequests[r.URL.Path] = true
		}
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Vary", "RSC, Next-Router-Segment-Prefetch")
		if r.URL.Path == "/" {
			fmt.Fprint(w, `<script>self.__next_f.push([0]);</script><a href="/guide/child">child</a>`)
			for i := 0; i < siblingCount; i++ {
				fmt.Fprintf(w, `<a href="/guide/sibling-%02d">sibling</a>`, i)
			}
			return
		}
		if r.Header.Get("Rsc") != "1" {
			return
		}
		w.Header().Set("Content-Type", "text/x-component")
		switch r.Header.Get("Next-Router-Segment-Prefetch") {
		case "/_tree":
			if treeRequestsAtFirst < 0 {
				treeRequestsAtFirst = len(siblingRequests)
			}
			fmt.Fprint(w, ":HL[\"/style.css\",\"style\"]\n0:{\"t\":{\"s\":\"guide\",\"c\":\"$Q1\"}}\n1:[[\"children\",{\"s\":{\"n\":\"slug\",\"t\":\"oc\"},\"c\":\"$Q2\"}]]\n2:[[\"children\",{\"s\":\"__PAGE__\"}]]\n")
		case "/guide/$oc$slug/__PAGE__":
			segmentSeen = true
			segmentRequests++
			if siblingRequestsAtSegment < 0 {
				siblingRequestsAtSegment = len(siblingRequests)
			}
			if segmentRequests == siblingCount+1 {
				siblingRequestsAtLastSegment = len(siblingRequests)
			}
			if r.Header.Get("Next-Url") != "/" {
				t.Error("protocol context lost")
			}
			fmt.Fprint(w, "0:{\"href\":\"/segment-content\"}\n")
		default:
			t.Errorf("unobserved segment %q", r.Header.Get("Next-Router-Segment-Prefetch"))
		}
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.Concurrency, opts.MaxDepth, opts.MaxURLs = 1, 1, 64
	opts.MaxResourceDepth = 0
	opts.StableHostQuota = true
	opts.OnDiscovery = func(r Result) { discoveries = append(discoveries, r) }
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rows, err := c.Crawl(context.Background(), srv.URL)
	rows = append(rows, discoveries...)
	found := false
	for _, row := range rows {
		if strings.HasSuffix(row.URL, "/segment-content") {
			found = true
		}
	}
	if err != nil || !segmentSeen || !found || siblingRequestsAtSegment >= siblingCount || segmentRequests < siblingCount+1 || siblingRequestsAtLastSegment >= siblingCount {
		t.Fatalf("route-tree continuations did not run before the sibling layer: %v sent=%v parsed=%v segments=%d treeRequestsAtFirst=%d siblingRequestsAtFirstSegment=%d siblingRequestsAtLastSegment=%d", err, segmentSeen, found, segmentRequests, treeRequestsAtFirst, siblingRequestsAtSegment, siblingRequestsAtLastSegment)
	}
}

func TestProtocolTreeFairnessAcrossWaves(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var pending []task
	for _, branch := range []string{"alpha", "beta", "gamma"} {
		for i := 0; i < 20; i++ {
			task := priorityTask(fmt.Sprintf("/renamed/%s/%d?_rsc=token", branch, i), "next-rsc:prefetch", false)
			task.kind = "rsc"
			task.headers = map[string]string{"Next-Router-Segment-Prefetch": "/_tree"}
			pending = append(pending, task)
		}
	}
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		ordered := c.fairFrontier(pending)
		chosen := ordered[:1]
		seen[strings.Split(chosen[0].url.Path, "/")[2]] = true
		c.rememberSchedule(chosen)
		pending = ordered[1:]
	}
	if len(seen) != 3 {
		t.Fatalf("one route branch monopolized protocol requests: %v", seen)
	}
}

func TestProtocolPrefersObservedDocumentSubtree(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var pending []task
	for _, path := range []string{"/global/events", "/different/learn", "/renamed/guide/page"} {
		task := priorityTask(path, "next-rsc:prefetch", false)
		task.kind = "rsc"
		task.headers = map[string]string{"Next-Url": "/renamed", "Next-Router-Segment-Prefetch": "/_tree"}
		pending = append(pending, task)
	}
	ordered := c.fairFrontier(pending)
	if ordered[0].url.Path != "/renamed/guide/page" || len(ordered) != 3 {
		t.Fatalf("context navigation not prioritized or global link dropped: %v", ordered)
	}
}

func TestProtocolPrioritizesOneUnresolvedTreePerNextURLContext(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	var pending []task
	for i := 0; i < 30; i++ {
		pending = append(pending, priorityTask(fmt.Sprintf("/docs/sibling-%02d", i), "a", false))
	}
	tree := func(path, nextURL string) task {
		t := priorityTask(path, "next-rsc:prefetch", false)
		t.kind = "rsc"
		t.headers = map[string]string{
			"Next-Router-Segment-Prefetch": "/_tree",
			"Next-Url":                     nextURL,
		}
		return t
	}
	pending = append(pending,
		tree("/docs?_rsc=first", "/docs"),
		tree("/docs?_rsc=duplicate-context", "/docs"),
		tree("/blog?_rsc=other-context", "/blog"),
	)

	ordered := c.fairFrontier(pending)
	if len(ordered) != len(pending) {
		t.Fatalf("scheduler lost tasks: got %d, want %d", len(ordered), len(pending))
	}
	if ordered[0].source != "next-rsc:prefetch" || ordered[0].headers["Next-Url"] != "/docs" {
		t.Fatalf("first unresolved route tree was not prioritized: %+v", ordered[0])
	}
	if ordered[21].source != "next-rsc:prefetch" || ordered[21].headers["Next-Url"] != "/blog" {
		t.Fatalf("a second context's route tree did not receive its bounded slot: %+v", ordered[21])
	}
}

func TestProtocolPromotesNextTreeOnlyAfterRouteGrowth(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	tree := func(token string) task {
		t := priorityTask("/docs?_rsc="+token, "next-rsc:prefetch", false)
		t.url.Scheme = "https"
		t.url.Host = "example.test"
		t.kind = "rsc"
		t.headers = map[string]string{
			"Next-Router-Segment-Prefetch": "/_tree",
			"Next-Url":                     "/docs",
		}
		return t
	}
	pending := make([]task, 0, 33)
	for i := 0; i < 30; i++ {
		pending = append(pending, priorityTask(fmt.Sprintf("/docs/sibling-%02d", i), "a", false))
	}
	pending = append(pending, tree("first"), tree("second"), tree("third"))

	first := c.prioritizeUnresolvedFlightTrees(pending)
	if first[0].source != "next-rsc:prefetch" {
		t.Fatalf("initial route tree was not prioritized: %+v", first[0])
	}
	remaining := first[1:] // The first tree has now been dispatched.
	unchanged := c.prioritizeUnresolvedFlightTrees(remaining)
	if unchanged[0].source == "next-rsc:prefetch" {
		t.Fatalf("same-context tree was repeatedly promoted without route growth: %+v", unchanged[0])
	}

	key := "https://example.test\n/docs"
	c.mu.Lock()
	c.flightContexts[key].routes = []parse2.FlightRoute{{Segment: "/docs/__PAGE__"}}
	c.mu.Unlock()
	updated := c.prioritizeUnresolvedFlightTrees(unchanged)
	if updated[0].source != "next-rsc:prefetch" {
		t.Fatalf("next route tree was not promoted after route growth: %+v", updated[0])
	}
}

func TestProtocolSchedulesDerivedSegmentsAheadOfTreeBurst(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	var pending []task
	for i := 0; i < 9; i++ {
		segment := priorityTask(fmt.Sprintf("/docs/app/getting-started/page-%d?_rsc=segment", i), "next-rsc:segment", false)
		segment.kind = "rsc"
		segment.depth = 2
		segment.headers = map[string]string{
			"Next-Url":                     "/docs/app/api-reference",
			"Next-Router-Segment-Prefetch": "/docs/app/getting-started/$page",
		}
		pending = append(pending, segment)
	}
	for i := 0; i < 1000; i++ {
		tree := priorityTask(fmt.Sprintf("/docs/app/api-reference?_rsc=tree-%d", i), "next-rsc:prefetch", false)
		tree.kind = "rsc"
		tree.depth = 2
		tree.headers = map[string]string{
			"Next-Url":                     "/docs/app/api-reference",
			"Next-Router-Segment-Prefetch": "/_tree",
		}
		pending = append(pending, tree)
	}

	ordered := c.fairFrontier(pending)
	for wave := 0; wave < 9; wave++ {
		segmentSlot := wave * 5
		if segmentSlot >= len(ordered) || ordered[segmentSlot].source != "next-rsc:segment" {
			t.Fatalf("derived segment did not receive wave %d slot: first=%+v", wave, ordered[:min(len(ordered), 15)])
		}
	}
}

func TestProtocolSegmentsReserveSlotsAheadOfDirectJSAndTreeBursts(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	var pending []task
	for i := 0; i < 1000; i++ {
		call := priorityTask(fmt.Sprintf("/api/data-%d", i), "js-ast:treesitter", false)
		call.method = "GET"
		call.evidence = "request-call"
		call.confidence = "certain"
		pending = append(pending, call)
	}
	for i := 0; i < 9; i++ {
		segment := priorityTask(fmt.Sprintf("/docs/app/page-%d?_rsc=segment", i), "next-rsc:segment", false)
		segment.kind = "rsc"
		segment.depth = 2
		pending = append(pending, segment)
	}
	for i := 0; i < 1000; i++ {
		tree := priorityTask(fmt.Sprintf("/docs?_rsc=tree-%d", i), "next-rsc:prefetch", false)
		tree.kind = "rsc"
		tree.depth = 2
		tree.headers = map[string]string{"Next-Router-Segment-Prefetch": "/_tree"}
		pending = append(pending, tree)
	}

	ordered := c.fairFrontier(pending)
	if len(ordered) != len(pending) {
		t.Fatalf("scheduler lost tasks: got %d, want %d", len(ordered), len(pending))
	}
	for wave := 0; wave < 9; wave++ {
		base := wave * 5
		if ordered[base].source != "next-rsc:segment" {
			t.Fatalf("wave %d did not reserve its first slot for a page segment: %+v", wave, ordered[base])
		}
		directCalls := 0
		for offset := 1; offset < 5; offset++ {
			if ordered[base+offset].source == "js-ast:treesitter" {
				directCalls++
			}
		}
		if directCalls < 3 {
			t.Fatalf("wave %d did not retain at least three direct-JS slots: %+v", wave, ordered[base:base+5])
		}
	}
}

func TestObservedAnchorPrecedesInferredRouteAtEqualPriority(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	anchor := priorityTask("/examples/component/index.html", "a", false)
	inferred := priorityTask("/generated", "route:route-table", false)
	ordered := c.fairFrontier([]task{inferred, anchor})
	if ordered[0].source != "a" {
		t.Fatalf("inferred route displaced observed anchor: %+v", ordered)
	}
}
