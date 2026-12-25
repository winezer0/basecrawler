package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/routeexec"
)

func TestRuntimeResponsesResumeEachDocumentWithoutSharingPrivateData(t *testing.T) {
	var mu sync.Mutex
	counts := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		counts[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/first", "/second":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<a href="/second">Second</a><script type="module" src="/shared.js"></script>`)
		case "/shared.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `export const routes=[];fetch('/input',{headers:{'X-Stage':'actual'}}).then(r=>r.json()).then(data=>fetch(data.next));`)
		case "/input":
			if r.Header.Get("X-Stage") != "actual" {
				t.Error("request header lost")
			}
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("Content-Type", "application/json")
			next := "/derived-first"
			if strings.Contains(r.Referer(), "/second") {
				next = "/derived-second"
			}
			fmt.Fprintf(w, `{"next":%q}`, next)
		case "/derived-first", "/derived-second":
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
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err = c.Crawl(ctx, server.URL+"/first"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if counts["/input"] != 2 || counts["/shared.js"] != 1 || counts["/derived-first"] != 1 || counts["/derived-second"] != 1 {
		t.Fatalf("context recovery or dedup failed: %v", counts)
	}
	if !c.Completion().Complete {
		t.Fatalf("response waits remain: %+v", c.Completion().Reasons)
	}
}

func TestRuntimeResponseRecoveryRequiresActiveCallsAndHonorsScope(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	page, _ := url.Parse("https://example.test/page")
	c.frontier.AddSeed(page)
	source := page.String() + "#entry"
	c.moduleTasks = map[string]task{source: {url: page, documentURL: page}}
	active := base.Request{Raw: "https://example.test/input", Method: "GET", Evidence: "executed-request-call"}
	outside := active
	outside.Raw = "https://outside.invalid/input"
	c.runtimeResponseCandidates = map[string][]base.Request{source: {active, outside}}
	c.runtimeResponseWaiting = map[string]map[string]bool{source: {
		responsePartition(c.moduleTasks[source]) + routeexec.ResponseKey("GET", active.Raw, nil):                       true,
		responsePartition(c.moduleTasks[source]) + routeexec.ResponseKey("GET", outside.Raw, nil):                      true,
		responsePartition(c.moduleTasks[source]) + routeexec.ResponseKey("GET", "https://example.test/cancelled", nil): true,
	}}
	pending := c.pendingRuntimeResponseTasks()
	if len(pending) != 1 || pending[0].url.String() != active.Raw {
		t.Fatalf("unexpected recovery: %+v", pending)
	}
	if !c.reserveTaskDispatch(pending[0]) || c.reserveTaskDispatch(pending[0]) || len(c.pendingRuntimeResponseTasks()) != 0 {
		t.Fatal("context input repeated")
	}
}

func TestResponseInputsPreserveSeparatePendingContexts(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://example.test/input")
	one, _ := url.Parse("https://example.test/one")
	two, _ := url.Parse("https://example.test/two")
	first := task{url: u, documentURL: one, responseInput: true}
	second := first
	second.documentURL = two
	c.trackPending([]task{first, second})
	c.beginRequest(first)
	if len(c.pendingRequests) != 1 || c.pendingRequests[pendingTaskIdentity(second)].DocumentURL != two.String() {
		t.Fatalf("pending context lost: %+v", c.pendingRequests)
	}
	if !c.reserveTaskDispatch(first) || !c.reserveTaskDispatch(second) || c.reserveTaskDispatch(first) {
		t.Fatal("context dispatch identity incorrect")
	}
}

func TestReplayBoundaryCoalescesOnlyEquivalentResponseTasks(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://example.test/input")
	first, _ := url.Parse("https://example.test/first")
	second, _ := url.Parse("https://example.test/second")
	ordinary := task{url: u, documentURL: first, headers: map[string]string{"X-Stage": "one"}}
	input := ordinary
	input.responseInput = true
	input.headers = map[string]string{"x-stage": "one"}
	other := input
	other.documentURL = second
	different := ordinary
	different.headers = map[string]string{"X-Stage": "two"}
	c.trackPending([]task{ordinary, input, other})
	got := c.coalesceRuntimeResponseTasks([]task{ordinary, input, other, different})
	if len(got) != 3 || !got[0].responseInput || !got[1].responseInput || got[2].responseInput || len(c.pendingRequests) != 2 {
		t.Fatalf("contexts or header variants merged: tasks=%+v pending=%+v", got, c.pendingRequests)
	}
	if len(c.attemptedURLs) != 0 || c.requestsAttempted != 0 {
		t.Fatal("coalescing fabricated an HTTP request")
	}
}

func TestOrdinaryResponseClearsInputWithEquivalentHeaderCase(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://example.test/input")
	page, _ := url.Parse("https://example.test/page")
	input := task{url: u, documentURL: page, headers: map[string]string{"X-Stage": "one"}, responseInput: true}
	ordinary := input
	ordinary.responseInput = false
	ordinary.headers = map[string]string{"x-stage": "one"}
	c.trackPending([]task{input})
	c.beginRequest(ordinary)
	if len(c.pendingRequests) != 0 {
		t.Fatalf("equivalent response remained pending: %+v", c.pendingRequests)
	}
}

func TestCancelledResponseReadsDoNotRemainWaiting(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	page, _ := url.Parse("https://example.test/page")
	c.moduleTasks = map[string]task{"entry": {documentURL: page}}
	active := base.Request{Raw: "https://example.test/input#fragment", Method: "GET", Evidence: "executed-request-call"}
	kept := page.String() + "\n" + routeexec.ResponseKey("GET", "https://example.test/input", nil)
	cancelled := page.String() + "\n" + routeexec.ResponseKey("GET", "https://example.test/cancelled", nil)
	c.runtimeResponseWaiting = map[string]map[string]bool{"entry": {kept: true, cancelled: true}}
	c.rememberRuntimeResponseCalls("entry", []base.Request{active})
	if len(c.runtimeResponseWaiting["entry"]) != 1 || !c.runtimeResponseWaiting["entry"][kept] {
		t.Fatalf("stale reads: %v", c.runtimeResponseWaiting)
	}
}

func TestPendingResponseReportDistinguishesReadyInputAndOmitsHeaders(t *testing.T) {
	for _, cached := range []bool{false, true} {
		t.Run(fmt.Sprint(cached), func(t *testing.T) {
			opts := testNoProbeOptions()
			message := ""
			opts.OnError = func(_ string, err error) { message = err.Error() }
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			key := "https://example.test/page\n" + routeexec.ResponseKey("GET", "https://example.test/input", map[string]string{"Authorization": "secret-header"})
			c.runtimeResponseWaiting = map[string]map[string]bool{"entry": {key: true}}
			c.modulePendingErrors = map[string]error{"entry": routeexec.ErrResponsePending}
			if cached {
				c.runtimeResponses = map[string]routeexec.HTTPResponse{key: {Status: 200}}
				c.runtimeResponseRevision = map[string]uint64{key: 1}
			}
			c.reportPendingModules()
			reason := "execution_dependency_unavailable"
			if cached {
				reason = "execution_input_ready_not_replayed"
			}
			if c.completionReasons[reason] != 1 || strings.Contains(message, "secret-header") {
				t.Fatalf("reasons=%v message=%s", c.completionReasons, message)
			}
		})
	}
}

func TestResponseDrivenClosurePaginationRunsToCompletion(t *testing.T) {
	var mu sync.Mutex
	counts := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		counts[r.URL.String()]++
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script type="module" src="/entry.js"></script>`)
		case "/entry.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `export const routes=[];let page=0;function next(){fetch('/step?n='+ ++page).then(r=>r.json()).then(data=>{if(data.more)setTimeout(next,10);else fetch('/completed')})}setTimeout(next,10);`)
		case "/step":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"more":%t}`, r.URL.Query().Get("n") != "3")
		case "/completed":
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
	mu.Lock()
	defer mu.Unlock()
	for _, target := range []string{"/step?n=1", "/step?n=2", "/step?n=3", "/completed"} {
		if counts[target] != 1 {
			t.Fatalf("pagination lost or repeated: %v", counts)
		}
	}
	if !c.Completion().Complete {
		t.Fatalf("finite pagination left pending: %+v", c.Completion().Reasons)
	}
}

func TestRejectedDuplicateDispatchClearsRequeuedPending(t *testing.T) {
	for _, input := range []bool{false, true} {
		t.Run(fmt.Sprintf("response-input-%t", input), func(t *testing.T) {
			c, err := New(testNoProbeOptions())
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			u, _ := url.Parse("https://example.test/input")
			request := task{url: u, method: "GET", responseInput: input}
			if !c.reserveTaskDispatch(request) {
				t.Fatal("initial dispatch rejected")
			}
			c.trackPending([]task{request})
			if c.reserveTaskDispatch(request) {
				t.Fatal("duplicate dispatched")
			}
			if len(c.pendingRequests) != 0 {
				t.Fatalf("duplicate left pending work: %v", c.pendingRequests)
			}
		})
	}
}
