package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestResourceAcceptDoesNotNegotiateHTML(t *testing.T) {
	var mu sync.Mutex
	observed := map[string]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		observed[r.URL.Path] = r.Header.Get("Accept")
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script type="module" src="/entry"></script><script src="/redirected"></script><a href="/page">page</a>`)
		case "/entry":
			if r.Header.Get("Accept") != "*/*" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `import "/component.js";`)
		case "/redirected":
			http.Redirect(w, r, "/dependency", http.StatusTemporaryRedirect)
		case "/dependency":
			if r.Header.Get("Accept") != "*/*" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `const loaded=true;`)
		case "/component.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `export const ready=true;`)
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<p>page</p>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	opts := testNoProbeOptions()
	opts.RouteExec = false
	opts.MaxDepth = 2
	opts.MaxURLs = 8
	opts.Concurrency = 1
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err = c.Crawl(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, path := range []string{"/entry", "/component.js", "/redirected", "/dependency"} {
		if observed[path] != "*/*" {
			t.Errorf("resource %s Accept=%q", path, observed[path])
		}
	}
	for _, path := range []string{"/", "/page"} {
		if !strings.Contains(observed[path], "text/html") {
			t.Errorf("page %s Accept=%q", path, observed[path])
		}
	}
}

func TestResourceAcceptPreservesExplicitHeadersAndOwnership(t *testing.T) {
	u, _ := url.Parse("https://example.test/module.js")
	for _, tc := range []struct {
		name    string
		global  http.Header
		headers map[string]string
		want    map[string]string
	}{
		{"default", nil, map[string]string{"X-Test": "original"}, map[string]string{"X-Test": "original", "Accept": "*/*"}},
		{"request", nil, map[string]string{"aCcEpT": "application/json"}, map[string]string{"aCcEpT": "application/json"}},
		{"global", http.Header{"aCcEpT": []string{"application/javascript"}}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Crawler{opts: &Options{Headers: tc.global}}
			got := c.resourceRequestHeaders(task{url: u, source: "script", attribute: "src", headers: tc.headers})
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("headers=%v want=%v", got, tc.want)
			}
			if tc.name == "default" {
				got["X-Test"] = "changed"
				if tc.headers["X-Test"] != "original" {
					t.Fatal("source headers mutated")
				}
			}
		})
	}
}

func TestObservedModuleDependencySurvivesResourceDepthBudget(t *testing.T) {
	opts := testNoProbeOptions()
	opts.MaxResourceDepth = 1
	opts.RouteExec = true
	opts.ExtractChunkGraph = true
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://example.test/app.js")
	c.frontier.AddSeed(u)
	c.rememberModuleBody(u.String(), []byte(`const labels=['dependency'];export const routes=[];import('./deep.js').then(()=>labels.push('ready'));`), task{url: u, source: "script", attribute: "src", resourceDepth: 1})
	pending := c.replayObservedModules(context.Background())
	if len(pending) != 0 {
		t.Fatalf("resource budget bypassed: %+v", pending)
	}
	found := false
	for _, result := range c.results {
		if result.URL == "https://example.test/deep.js" {
			found = true
			if result.StatusCode != 0 {
				t.Fatalf("unobserved response: %+v", result)
			}
		}
	}
	if !found {
		t.Fatal("budget-deferred dependency was not reported")
	}
}
