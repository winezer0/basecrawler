package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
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
			if strings.HasSuffix(result.URL, path) {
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
