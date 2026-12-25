package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/winezer0/basecrawler/base"
)

func TestDiscoveryDedupStorageIsOptionalAndBounded(t *testing.T) {
	opts := testNoProbeOptions()
	opts.MaxSeen = 1
	var emitted atomic.Int32
	opts.OnDiscovery = func(Result) { emitted.Add(1) }
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	seed, _ := url.Parse("https://example.test/")
	c.frontier.AddSeed(seed)

	c.recordDiscovery(base.NewRequest("https://example.test/one", "test"), nil, 0, "")
	c.recordDiscovery(base.NewRequest("https://example.test/two", "test"), nil, 0, "")
	if emitted.Load() != 1 || len(c.discoveries) != 1 {
		t.Fatalf("discovery cap not enforced: emitted=%d stored=%d", emitted.Load(), len(c.discoveries))
	}
	if c.completionReasons["source_edge_limit"] != 1 {
		t.Fatalf("discovery overflow was not reported: %#v", c.completionReasons)
	}

	withoutSink, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer withoutSink.Close()
	withoutSink.recordDiscovery(base.NewRequest("https://example.test/one", "test"), nil, 0, "")
	if withoutSink.discoveries != nil {
		t.Fatalf("discovery dedup state allocated without a sink: %d entries", len(withoutSink.discoveries))
	}
}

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

func TestSelfExpandingRelativeEndpointIsRecordedButNotFetched(t *testing.T) {
	const repeatedPath = "/en/concepts/components/en-/en/concepts/components/pages/"
	var normalHits, repeatedHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/en/concepts/components/":
			fmt.Fprint(w, `<script>const good = "pages/"; const recursive = "en-/en/concepts/components/pages/";</script>`)
		case "/en/concepts/components/pages/":
			normalHits.Add(1)
			fmt.Fprint(w, `<main>normal child</main>`)
		case repeatedPath:
			repeatedHits.Add(1)
			fmt.Fprint(w, `<main>recursive child</main>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	opts := testNoProbeOptions()
	opts.MaxDepth = 1
	opts.Concurrency = 1
	opts.MaxURLs = 20
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	var discoveries []Result
	opts.OnDiscovery = func(r Result) { discoveries = append(discoveries, r) }
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Crawl(context.Background(), server.URL+"/en/concepts/components/"); err != nil {
		t.Fatal(err)
	}
	if normalHits.Load() != 1 || repeatedHits.Load() != 0 {
		t.Fatalf("normal/repeated child requests = %d/%d, want 1/0", normalHits.Load(), repeatedHits.Load())
	}

	foundDiscovery := false
	for _, row := range discoveries {
		if strings.HasSuffix(row.URL, repeatedPath) {
			foundDiscovery = row.StatusCode == 0 && row.Source == "inline-script:relative"
		}
	}
	if !foundDiscovery {
		t.Fatalf("repeated path discovery missing or falsely marked fetched: %+v", discoveries)
	}
	foundPending := false
	for _, pending := range c.Completion().Unvisited {
		if strings.HasSuffix(pending.URL, repeatedPath) {
			foundPending = pending.QueueState == "not_queued" && pending.Reason == "relative_path_self_expansion"
		}
	}
	if !foundPending {
		t.Fatalf("repeated path deferral missing: %+v", c.Completion().Unvisited)
	}
}

func TestRepeatedSingleSegmentRelativeEndpointIsRecordedButNotFetched(t *testing.T) {
	const seedPath = "/en/concepts/components/pages/pages/"
	const repeatedPath = "/en/concepts/components/pages/pages/pages/"
	const normalPath = "/en/concepts/components/pages/pages/details/"
	var normalHits, repeatedHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case seedPath:
			fmt.Fprint(w, `<script>const good = "details/"; const recursive = "pages/";</script>`)
		case normalPath:
			normalHits.Add(1)
			fmt.Fprint(w, `<main>normal child</main>`)
		case repeatedPath:
			repeatedHits.Add(1)
			fmt.Fprint(w, `<main>recursive child</main>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	opts := testNoProbeOptions()
	opts.MaxDepth = 1
	opts.Concurrency = 1
	opts.MaxURLs = 20
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	var discoveries []Result
	opts.OnDiscovery = func(r Result) { discoveries = append(discoveries, r) }
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Crawl(context.Background(), server.URL+seedPath); err != nil {
		t.Fatal(err)
	}
	if normalHits.Load() != 1 || repeatedHits.Load() != 0 {
		t.Fatalf("normal/repeated child requests = %d/%d, want 1/0", normalHits.Load(), repeatedHits.Load())
	}
	foundDiscovery, foundPending := false, false
	for _, row := range discoveries {
		if strings.HasSuffix(row.URL, repeatedPath) {
			foundDiscovery = row.StatusCode == 0 && row.Source == "inline-script:relative"
		}
	}
	for _, pending := range c.Completion().Unvisited {
		if strings.HasSuffix(pending.URL, repeatedPath) {
			foundPending = pending.QueueState == "not_queued" && pending.Reason == "relative_path_self_expansion"
		}
	}
	if !foundDiscovery || !foundPending {
		t.Fatalf("repeated segment was not accurately audited: discoveries=%+v pending=%+v", discoveries, c.Completion().Unvisited)
	}
}

func TestCanonicalSelfAliasIsRecordedButNotFetched(t *testing.T) {
	const seedPath = "/en/concepts/components/pages/pages/utils/"
	const canonicalAliasPath = "/en/concepts/components/pages/pages/utils"
	const childPath = "/en/concepts/components/pages/pages/utils/details/"
	var canonicalHits, childHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case seedPath:
			fmt.Fprintf(w, `<link rel="canonical" href="%s"><meta property="og:url" content="%s"><a href="details/">details</a>`, canonicalAliasPath, canonicalAliasPath)
		case canonicalAliasPath:
			canonicalHits.Add(1)
			fmt.Fprint(w, `<main>slash alias</main>`)
		case childPath:
			childHits.Add(1)
			fmt.Fprint(w, `<main>real child</main>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	opts := testNoProbeOptions()
	opts.MaxDepth = 1
	opts.Concurrency = 1
	opts.MaxURLs = 20
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	var discoveries []Result
	opts.OnDiscovery = func(r Result) { discoveries = append(discoveries, r) }
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Crawl(context.Background(), server.URL+seedPath); err != nil {
		t.Fatal(err)
	}
	if canonicalHits.Load() != 0 || childHits.Load() != 1 {
		t.Fatalf("canonical/child requests = %d/%d, want 0/1", canonicalHits.Load(), childHits.Load())
	}
	foundLinkDiscovery, foundMetaDiscovery, foundPending := false, false, false
	for _, row := range discoveries {
		if strings.HasSuffix(row.URL, canonicalAliasPath) && row.StatusCode == 0 {
			foundLinkDiscovery = foundLinkDiscovery || row.Source == "link" && row.Tag == "link" && row.Attribute == "href"
			foundMetaDiscovery = foundMetaDiscovery || row.Source == "meta-og:url" && row.Tag == "meta" && row.Attribute == "content"
		}
	}
	for _, pending := range c.Completion().Unvisited {
		if strings.HasSuffix(pending.URL, canonicalAliasPath) {
			foundPending = pending.QueueState == "not_queued" && pending.Reason == "self_url_slash_alias"
		}
	}
	if !foundLinkDiscovery || !foundMetaDiscovery || !foundPending {
		t.Fatalf("canonical alias was not accurately audited: discoveries=%+v pending=%+v", discoveries, c.Completion().Unvisited)
	}
}

func TestSitemapDiscoveryIncludesURLsSkippedByFetchBudget(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "Sitemap: /sitemap.xml")
	})
	mux.HandleFunc("/sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprint(w, `<urlset><url><loc>/page-a</loc></url><url><loc>/page-b</loc></url><url><loc>/page-c</loc></url></urlset>`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><body>home</body></html>`)
	})
	for _, path := range []string{"/page-a", "/page-b", "/page-c"} {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<html><body>page</body></html>`)
		})
	}
	server := httptest.NewServer(mux)
	defer server.Close()

	opts := testNoProbeOptions()
	opts.MaxDepth = 1
	opts.MaxURLs = 1 // The seed consumes the entire request budget.
	var mu sync.Mutex
	evidence := make(map[string]Result)
	opts.OnDiscovery = func(r Result) {
		if r.Source != "sitemap" {
			return
		}
		mu.Lock()
		evidence[r.URL] = r
		mu.Unlock()
	}
	crawler, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer crawler.Close()

	results, err := crawler.Crawl(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	responses := 0
	for _, row := range results {
		if row.StatusCode > 0 {
			responses++
		}
	}
	if responses != 1 || crawler.Completion().RequestsAttempted != 1 {
		t.Fatalf("fetch budget changed: got %d responses, completion=%+v", responses, crawler.Completion())
	}
	for _, path := range []string{"/page-a", "/page-b", "/page-c"} {
		url := server.URL + path
		row, ok := evidence[url]
		if !ok {
			t.Errorf("missing sitemap discovery evidence for %s", url)
			continue
		}
		if row.StatusCode != 0 {
			t.Errorf("discovery should not claim a response for unrequested URL %s: %+v", url, row)
		}
	}
}

func TestLLMSDiscoveryIncludesNestedMarkdownRoutesWithinBudget(t *testing.T) {
	var nestedFetches atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/llms.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "- [Quick start](/docs/quick-start.md)\n- [Full text](/docs/llms-full.txt)\n- [Nested index](/docs/llms.txt)\n- [External](https://external.example/skip.md)\n")
	})
	mux.HandleFunc("/docs/llms.txt", func(w http.ResponseWriter, r *http.Request) {
		nestedFetches.Add(1)
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "- [Deep guide](/docs/deep-guide.md)\n- [Full text](/docs/llms-full.txt)\n")
	})
	var fullTextFetches atomic.Int32
	mux.HandleFunc("/docs/llms-full.txt", func(w http.ResponseWriter, r *http.Request) {
		fullTextFetches.Add(1)
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "- [Stale guide](/docs/stale-guide.md)\n")
	})
	mux.HandleFunc("/start.html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><body>home</body></html>`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	opts := DefaultOptions()
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = true
	opts.FuzzPaths = false
	opts.ProbeOpenAPI = false
	opts.MaxDepth = 1
	opts.MaxURLs = 1 // The seed consumes the entire request budget.
	opts.RateLimit = 0
	var mu sync.Mutex
	evidence := make(map[string]Result)
	opts.OnDiscovery = func(r Result) {
		if !strings.HasPrefix(r.Source, "llms") {
			return
		}
		mu.Lock()
		evidence[r.URL] = r
		mu.Unlock()
	}
	crawler, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer crawler.Close()

	results, err := crawler.Crawl(context.Background(), server.URL+"/start.html")
	if err != nil {
		t.Fatal(err)
	}
	responses := 0
	for _, row := range results {
		if row.StatusCode > 0 {
			responses++
		}
	}
	if responses != 1 || crawler.Completion().RequestsAttempted != 1 {
		t.Fatalf("fetch budget changed: got %d responses, completion=%+v", responses, crawler.Completion())
	}
	if nestedFetches.Load() != 1 {
		t.Fatalf("nested llms index fetched %d times, want once", nestedFetches.Load())
	}
	if fullTextFetches.Load() != 0 {
		t.Fatalf("full llms payload fetched %d times, want zero", fullTextFetches.Load())
	}
	for _, path := range []string{"/docs/quick-start.html", "/docs/deep-guide.html"} {
		if _, ok := evidence[server.URL+path]; !ok {
			t.Errorf("missing llms discovery evidence for %s", server.URL+path)
		}
	}
	if _, ok := evidence["https://external.example/skip.html"]; ok {
		t.Error("out-of-origin llms link should not be discovered")
	}
}
