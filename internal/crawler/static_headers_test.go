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
)

func TestStaticRequestHeadersReachOnlyTheirOwnTarget(t *testing.T) {
	const source = `
fetch("/api/fetch", {headers: {"X-Request-Context": "fetch"}});
axios.get("/api/axios", {headers: {"X-Request-Context": "axios"}});
$.ajax({url: "/api/jquery", headers: {"X-Request-Context": "jquery"}});
const xhr = new XMLHttpRequest();
xhr.open("GET", "/api/xhr");
xhr.setRequestHeader("X-Request-Context", "xhr");
xhr.send();
`
	want := map[string]string{
		"/api/fetch":  "fetch",
		"/api/axios":  "axios",
		"/api/jquery": "jquery",
		"/api/xhr":    "xhr",
	}
	var mu sync.Mutex
	received := make(map[string]string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script src="/app.js"></script>`)
		case "/app.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, source)
		default:
			expected, ok := want[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			got := r.Header.Get("X-Request-Context")
			mu.Lock()
			received[r.URL.Path] = got
			mu.Unlock()
			if got != expected {
				w.WriteHeader(http.StatusBadRequest)
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"ok":%t}`, got == expected)
		}
	}))
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.MaxDepth, opts.MaxURLs, opts.Concurrency = 2, 10, 1
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.RouteExec, opts.Deobfuscate, opts.DeobfExec = false, false, false
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	results, err := c.Crawl(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}

	for path, expected := range want {
		if got := received[path]; got != expected {
			t.Errorf("wire header for %s = %q, want %q (all received: %v)", path, got, expected, received)
		}
		found := false
		for _, result := range results {
			if strings.HasSuffix(result.URL, path) && result.StatusCode > 0 {
				found = true
				if result.StatusCode != http.StatusOK {
					t.Errorf("%s returned HTTP %d", path, result.StatusCode)
				}
				if result.Headers["X-Request-Context"] != expected {
					t.Errorf("recorded headers for %s = %v", path, result.Headers)
				}
				break
			}
		}
		if !found {
			t.Errorf("missing result for %s in %+v", path, results)
		}
	}
}

func TestSameURLWithDifferentStaticHeadersDispatchesBothContexts(t *testing.T) {
	const source = `
fetch("/api/shared", {headers: {"X-Request-Context": "first"}});
fetch("/api/shared", {headers: {"X-Request-Context": "first"}});
fetch("/api/shared", {headers: {"X-Request-Context": "second"}});
`
	want := map[string]bool{"first": true, "second": true}
	var mu sync.Mutex
	received := make(map[string]int)
	targetRequests := 0
	totalRequests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		totalRequests++
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script src="/app.js"></script>`)
		case "/app.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, source)
		case "/api/shared":
			value := r.Header.Get("X-Request-Context")
			mu.Lock()
			targetRequests++
			received[value]++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if !want[value] {
				w.WriteHeader(http.StatusBadRequest)
			}
			fmt.Fprint(w, `{"ok":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.MaxDepth, opts.MaxURLs, opts.Concurrency = 2, 10, 1
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.RouteExec, opts.Deobfuscate, opts.DeobfExec = false, false, false
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	results, err := c.Crawl(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	gotTargetRequests, gotTotalRequests := targetRequests, totalRequests
	gotReceived := map[string]int{"first": received["first"], "second": received["second"]}
	mu.Unlock()
	if gotTargetRequests != 2 || gotReceived["first"] != 1 || gotReceived["second"] != 1 {
		t.Fatalf("target requests = %d, received contexts = %v; want one request per header context; results = %+v", gotTargetRequests, gotReceived, results)
	}
	if gotTotalRequests != 4 {
		t.Fatalf("local HTTP requests = %d, want 4 (entry, script, two request contexts)", gotTotalRequests)
	}
	found := make(map[string]bool)
	for _, result := range results {
		if !strings.HasSuffix(result.URL, "/api/shared") || result.StatusCode == 0 {
			continue
		}
		value := result.Headers["X-Request-Context"]
		found[value] = true
		if result.StatusCode != http.StatusOK {
			t.Errorf("result for header context %q returned HTTP %d", value, result.StatusCode)
		}
	}
	if !found["first"] || !found["second"] {
		t.Errorf("results omitted a header context: found %v", found)
	}
}

func TestHeaderAndNoHeaderContextsAreOrderIndependent(t *testing.T) {
	cases := []struct {
		name   string
		source string
	}{
		{
			name: "no header first",
			source: `fetch("/api/shared");
fetch("/api/shared", {headers: {"X-Request-Context": "auth"}});`,
		},
		{
			name: "header first",
			source: `fetch("/api/shared", {headers: {"X-Request-Context": "auth"}});
fetch("/api/shared");`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			received := make(map[string]int)
			totalRequests := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				totalRequests++
				mu.Unlock()
				switch r.URL.Path {
				case "/":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, `<script src="/app.js"></script>`)
				case "/app.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, tc.source)
				case "/api/shared":
					value := r.Header.Get("X-Request-Context")
					mu.Lock()
					received[value]++
					mu.Unlock()
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{"ok":true}`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			opts := testNoProbeOptions()
			opts.MaxDepth, opts.MaxURLs, opts.Concurrency = 2, 10, 1
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			opts.RouteExec, opts.Deobfuscate, opts.DeobfExec = false, false, false
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			results, err := c.Crawl(context.Background(), srv.URL)
			if err != nil {
				t.Fatal(err)
			}

			mu.Lock()
			gotReceived := map[string]int{"": received[""], "auth": received["auth"]}
			gotTotal := totalRequests
			mu.Unlock()
			if gotReceived[""] != 1 || gotReceived["auth"] != 1 || gotTotal != 4 {
				t.Fatalf("received contexts = %v, total requests = %d; want one per context and 4 local requests; results = %+v", gotReceived, gotTotal, results)
			}
		})
	}
}

func TestDispatchTaskKeyTreatsHeaderNamesCaseInsensitively(t *testing.T) {
	u, err := url.Parse("https://example.test/api/shared")
	if err != nil {
		t.Fatal(err)
	}
	first := dispatchTaskKey(task{url: u, headers: map[string]string{"X-Request-Context": "auth"}})
	caseVariant := dispatchTaskKey(task{url: u, headers: map[string]string{"x-request-context": "auth"}})
	differentValue := dispatchTaskKey(task{url: u, headers: map[string]string{"X-Request-Context": "guest"}})
	if first != caseVariant {
		t.Errorf("header name case created duplicate dispatch keys: %q != %q", first, caseVariant)
	}
	if first == differentValue {
		t.Errorf("different header values shared dispatch key %q", first)
	}
}

func TestStaticPOSTHeadersAreReportedWithoutReplayingPOST(t *testing.T) {
	const source = `
axios.post("/api/post", {item: 1}, {headers: {"X-Request-Context": "post"}});
`
	var mu sync.Mutex
	var targetMethods []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script src="/app.js"></script>`)
		case "/app.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, source)
		case "/api/post":
			mu.Lock()
			targetMethods = append(targetMethods, r.Method)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.MaxDepth, opts.MaxURLs, opts.Concurrency = 2, 10, 1
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.FollowFormActions = false
	opts.RouteExec, opts.Deobfuscate, opts.DeobfExec = false, false, false
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	results, err := c.Crawl(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	methods := append([]string(nil), targetMethods...)
	mu.Unlock()
	if len(methods) != 0 {
		t.Fatalf("non-GET interface was replayed with methods %v", methods)
	}
	found := false
	for _, result := range results {
		if !strings.HasSuffix(result.URL, "/api/post") || result.Method != http.MethodPost {
			continue
		}
		found = true
		if result.Confidence != "interface" || result.StatusCode != 0 || result.Headers["X-Request-Context"] != "post" {
			t.Errorf("POST interface result = %+v", result)
		}
	}
	if !found {
		t.Fatalf("POST interface was not reported: %+v", results)
	}
}
