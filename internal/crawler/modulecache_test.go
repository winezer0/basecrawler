package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/fetcher"
	"github.com/winezer0/basecrawler/internal/routeexec"
)

func TestModuleExecutionUsesDefaultAndConfiguredMedia(t *testing.T) {
	for _, mobile := range []bool{false, true} {
		opts := testNoProbeOptions()
		if mobile {
			e := base.DefaultMediaEnvironment()
			e.Width = 390
			opts.MediaEnvironment = &e
		}
		c, err := New(opts)
		if err != nil {
			t.Fatal(err)
		}
		got, err := routeexec.ExtractByExec([]byte(`export const routes=[];const size=matchMedia("(width < 768px)").matches?"small":"large";fetch("/"+size);`), c.moduleExecOptions("https://example.test/app.js"))
		c.Close()
		want := "/large"
		if mobile {
			want = "/small"
		}
		if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != want {
			t.Fatalf("mobile=%v got=%+v err=%v", mobile, got, err)
		}
	}
	opts := testNoProbeOptions()
	opts.MediaEnvironment = &base.MediaEnvironment{Width: -1}
	if c, err := New(opts); err == nil {
		c.Close()
		t.Fatal("invalid media accepted")
	}
}

func TestRememberModuleCachesHundredsOfSmallBundles(t *testing.T) {
	c := &Crawler{opts: &Options{RouteExec: true}}
	for i := 0; i < 300; i++ {
		u, err := url.Parse(fmt.Sprintf("https://example.test/module-%02d.js", i))
		if err != nil {
			t.Fatal(err)
		}
		c.rememberModule(&fetcher.Response{
			URL: u, StatusCode: http.StatusOK, ContentType: "application/javascript",
			Body: []byte("export const moduleValue = true;"),
		}, task{url: u})
	}
	if got := len(c.moduleBodies); got != 300 {
		t.Fatalf("cached modules = %d, want all 300", got)
	}
	if got := c.completionReasons["module_cache_limit"]; got != 0 {
		t.Fatalf("module cache unexpectedly limited: %d", got)
	}
}

func TestCrawlReplaysRouteEntryWithDownloadedDependency(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script type="module" src="/entry.js"></script>`)
		case "/entry.js":
			fmt.Fprint(w, `import {names} from "./data.js"; export const routes=names.map(function(n){return {path:"/"+n}});`)
		case "/data.js":
			fmt.Fprint(w, `export const names=["discovered-one","discovered-two"];`)
		default:
			w.Header().Set("Content-Type", "text/html")
		}
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	opts.Concurrency = 1
	opts.MaxDepth = 3
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rows, err := c.Crawl(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, row := range rows {
		if row.StatusCode == 200 {
			found[strings.TrimPrefix(row.URL, srv.URL)] = true
		}
	}
	if !found["/discovered-one"] || !found["/discovered-two"] {
		t.Fatalf("routes not requested: %v", found)
	}
}

func TestCrawlRetriesExtensionlessESMModuleWithJS(t *testing.T) {
	fetched := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched[r.URL.Path]++
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script type="module" src="/entry.js"></script><a href="/ordinary-missing">Missing page</a>`)
		case "/entry.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `import "./nodes/2";`)
		case "/nodes/2":
			http.NotFound(w, r)
		case "/nodes/2.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `fetch("/api/client-visible");`)
		case "/api/client-visible":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"ok":true}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.Concurrency, opts.MaxDepth, opts.MaxResourceDepth, opts.MaxURLs = 1, 2, 4, 20
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rows, err := c.Crawl(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if fetched["/nodes/2"] != 1 || fetched["/nodes/2.js"] != 1 {
		t.Fatalf("expected only the proven extensionless import fallback, got %v", fetched)
	}
	if fetched["/ordinary-missing.js"] != 0 {
		t.Fatalf("ordinary navigation was given a module extension fallback: %v", fetched)
	}
	foundAPI := false
	for _, row := range rows {
		if row.URL == srv.URL+"/api/client-visible" && row.Method == "GET" {
			foundAPI = true
		}
	}
	if !foundAPI {
		t.Fatalf("client source in resolved module was not analyzed: %+v", rows)
	}
}

func TestViteVirtualModuleDoesNotSpendResourceDepthSlot(t *testing.T) {
	fetched := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched[r.URL.Path] = true
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script type="module" src="/entry.js"></script>`)
		case "/entry.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `import "/@id/virtual:app/routes.mjs";`)
		case "/@id/virtual:app/routes.mjs":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `import "/src/routes/+page.js";`)
		case "/src/routes/+page.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `fetch("/api/catalog");`)
		case "/api/catalog":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"items":[]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.Concurrency = 1
	opts.MaxDepth = 1
	opts.MaxResourceDepth = 2
	opts.MaxURLs = 20
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Crawl(context.Background(), srv.URL); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/entry.js", "/@id/virtual:app/routes.mjs", "/src/routes/+page.js", "/api/catalog"} {
		if !fetched[path] {
			t.Errorf("request %q was blocked before reaching the application API; fetched=%v", path, fetched)
		}
	}
}

func TestFairnessPersistsAcrossWaves(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var pending []task
	for i := 0; i < 30; i++ {
		asset := priorityTask(fmt.Sprintf("/assets/%d.js", i), "script", false)
		asset.attribute = "src"
		pending = append(pending, asset)
	}
	for _, branch := range []string{"a", "b", "c", "d", "e", "f"} {
		for j := 0; j < 10; j++ {
			p := priorityTask(fmt.Sprintf("/%s/%d", branch, j), "a", false)
			p.depth = 1
			pending = append(pending, p)
		}
	}
	deep := priorityTask("/deep/content", "a", false)
	deep.depth = 2
	pending = append(pending, deep)
	seen := map[string]bool{}
	for i := 0; i < 5; i++ {
		ordered := c.fairFrontier(pending)
		selected := ordered[:5]
		c.rememberSchedule(selected)
		for _, task := range selected {
			seen[task.url.Path] = true
		}
		pending = ordered[5:]
	}
	if !seen["/deep/content"] || !seen["/f/0"] {
		t.Fatalf("cross-wave starvation: %v", seen)
	}
}

func TestStaticESMImportsKeepResourceSemantics(t *testing.T) {
	fetched := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched[r.URL.Path] = true
		w.Header().Set("Content-Type", "application/javascript")
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script src="/entry.js"></script><a href="/other">other</a>`)
		case "/entry.js":
			fmt.Fprint(w, `import {value} from "./dependency.js"; export const entry=value;`)
		case "/dependency.js":
			fmt.Fprint(w, `export {value} from "./leaf.js";`)
		case "/leaf.js":
			fmt.Fprint(w, `export const value=fetch("/api/actual");`)
		default:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{}`)
		}
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	opts.Concurrency = 1
	opts.MaxDepth = 1
	opts.MaxResourceDepth = 4
	opts.MaxURLs = 8
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, err = c.Crawl(context.Background(), srv.URL)
	if err != nil || !fetched["/api/actual"] || !fetched["/leaf.js"] {
		t.Fatalf("module imports spent navigation depth or lost priority: %v %v", err, fetched)
	}
}

func TestBundlerResourceTableKeepsDependencyLane(t *testing.T) {
	var discoveries []Result
	fetched := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched[r.URL.Path] = true
		w.Header().Set("Content-Type", "application/javascript")
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script src="/entry.js"></script>`)
			for i := 0; i < 30; i++ {
				fmt.Fprintf(w, `<a href="/menu/%d">menu</a>`, i)
			}
		case "/entry.js":
			fmt.Fprint(w, `const dependencies=["./renamed.mjs"]; export const lookup=i=>dependencies[i];`)
		case "/renamed.mjs":
			fmt.Fprint(w, `fetch("/api/from-resource-table");`)
		default:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{}`)
		}
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.Concurrency, opts.MaxDepth, opts.MaxURLs = 1, 1, 8
	opts.MaxResourceDepth = 4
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
		if strings.HasSuffix(row.URL, "/api/from-resource-table") {
			found = true
		}
	}
	if err != nil || !fetched["/renamed.mjs"] || !found {
		t.Fatalf("dependency table lost under navigation budget: %v %v", err, fetched)
	}
}
