package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDiscoveryKeepsParentsAndMethodsWithoutDuplicateFetch(t *testing.T) {
	var fetched atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<a href="/a">a</a><a href="/b">b</a>`)
		case "/a":
			fmt.Fprint(w, `<a href="/shared">same</a><a href="/shared">duplicate</a><form method="POST" action="/shared"></form>`)
		case "/b":
			fmt.Fprint(w, `<a href="/shared">same</a>`)
		case "/shared":
			fetched.Add(1)
			fmt.Fprint(w, `ok`)
		}
	}))
	defer server.Close()
	opts := DefaultOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FuzzPaths, opts.ProbeOpenAPI = false, false, false, false
	var evidence []Result
	opts.OnDiscovery = func(r Result) {
		if strings.HasSuffix(r.URL, "/shared") {
			evidence = append(evidence, r)
		}
	}
	crawler, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer crawler.Close()
	if _, err := crawler.Crawl(context.Background(), server.URL); err != nil {
		t.Fatal(err)
	}
	if fetched.Load() != 1 {
		t.Fatalf("navigation changed: shared fetched %d times", fetched.Load())
	}
	if len(evidence) != 3 {
		t.Fatalf("want two parents plus POST evidence, got %+v", evidence)
	}
	for _, row := range evidence {
		if row.StatusCode != 0 {
			t.Fatalf("discovery falsely claims response: %+v", row)
		}
	}
}
