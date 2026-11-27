package crawler

import (
	"net/url"
	"testing"

	"github.com/winezer0/basecrawler/base"
)

func TestASTSourceLiteralIsClueAndDoesNotBlockExplicitRequest(t *testing.T) {
	opts := testNoProbeOptions()
	opts.NoiseFilter = true
	var results []Result
	var discoveries []Result
	opts.OnResult = func(r Result) { results = append(results, r) }
	opts.OnDiscovery = func(r Result) { discoveries = append(discoveries, r) }
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	baseURL, _ := url.Parse("https://example.test/")
	c.frontier.AddSeed(baseURL)
	tasks := c.toTasks([]base.Request{
		{Raw: "/src/App.js", Source: "js-ast:goja", Evidence: "literal"},
		{Raw: "/src/styles.css", Source: "js-ast:goja", Evidence: "literal"},
		{Raw: "/api/search", Source: "js-ast:treesitter", Evidence: "literal"},
		{Raw: "/src/App.js", Source: "js-ast:goja", Evidence: "request-call"},
		{Raw: "/api/catalog", Method: "GET", Source: "js-ast:treesitter", Evidence: "request-call"},
	}, baseURL, 1, baseURL.String())

	if len(tasks) != 2 || tasks[0].url.String() != "https://example.test/src/App.js" ||
		tasks[1].url.String() != "https://example.test/api/catalog" {
		t.Fatalf("explicit request call was blocked by the earlier literal clue: %+v", tasks)
	}
	if tasks[0].deferPage {
		t.Fatalf("explicit request to the deployed path should remain a primary candidate: %+v", tasks[0])
	}
	if len(results) != 2 {
		t.Fatalf("non-CSS standalone literals should remain as clues without scheduling: %+v", results)
	}
	wantClues := map[string]bool{
		"https://example.test/src/App.js": false,
		"https://example.test/api/search": false,
	}
	for _, result := range results {
		if result.Confidence != "clue" || result.Evidence != "literal" {
			t.Fatalf("source-tree literal should be an unrequested clue: %+v", result)
		}
		if _, ok := wantClues[result.URL]; ok {
			wantClues[result.URL] = true
		}
	}
	if !wantClues["https://example.test/src/App.js"] {
		t.Fatalf("standalone source/API paths should be emitted as unrequested clues: %+v", results)
	}
	if len(discoveries) != 5 {
		t.Fatalf("discovery evidence should preserve both candidate origins: %+v", discoveries)
	}
	var sawClue, sawCall bool
	for _, discovery := range discoveries {
		sawClue = sawClue || discovery.Evidence == "literal" && discovery.Confidence == "clue"
		sawCall = sawCall || discovery.Evidence == "request-call"
		if discovery.URL == "https://example.test/api/search" &&
			(discovery.Evidence != "literal" || discovery.Confidence != "clue") {
			t.Fatalf("bare API literal should be recorded as a non-fetchable clue: %+v", discovery)
		}
	}
	var sawCSSDiscovery bool
	for _, discovery := range discoveries {
		if discovery.URL == "https://example.test/src/styles.css" && discovery.Evidence == "literal" {
			sawCSSDiscovery = true
			break
		}
	}
	if !sawCSSDiscovery {
		t.Fatalf("CSS clue should remain in discovery evidence: %+v", discoveries)
	}
	if !sawClue || !sawCall {
		t.Fatalf("discovery evidence lost semantic source: %+v", discoveries)
	}
}

func TestIsAPIPathLiteral(t *testing.T) {
	for _, path := range []string{"/api/search", "/v2/orders", "/graphql", "/services/users", "https://api.example.test/v1/items"} {
		if !isAPIPathLiteral(path) {
			t.Errorf("expected API-looking path %q", path)
		}
	}
	for _, path := range []string{"/about", "/apiary/about", "/v1ish/home", "/assets/app.js"} {
		if isAPIPathLiteral(path) {
			t.Errorf("unexpected API-looking path %q", path)
		}
	}
}

func TestUncalledASTExpressionIsClueButExplicitRequestStillRuns(t *testing.T) {
	opts := testNoProbeOptions()
	opts.NoiseFilter = true
	var results []Result
	opts.OnResult = func(r Result) { results = append(results, r) }
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	baseURL, _ := url.Parse("https://example.test/")
	c.frontier.AddSeed(baseURL)
	tasks := c.toTasks([]base.Request{
		{Raw: "/api/maybe", Source: "js-ast:goja", Evidence: "expression", Confidence: "certain"},
		{Raw: "/api/maybe", Source: "js-ast:goja", Evidence: "request-call", Confidence: "certain"},
	}, baseURL, 1, baseURL.String())
	if len(tasks) != 1 || tasks[0].evidence != "request-call" {
		t.Fatalf("only the explicit request sink should be scheduled: %+v", tasks)
	}
	if len(results) != 1 || results[0].Confidence != "clue" || results[0].Evidence != "expression" {
		t.Fatalf("unbound expression should remain visible as a clue: %+v", results)
	}
}

func TestRouteTemplateFromAnySourceIsNotQueued(t *testing.T) {
	opts := testNoProbeOptions()
	opts.NoiseFilter = true
	var results []Result
	opts.OnResult = func(r Result) { results = append(results, r) }
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	baseURL, _ := url.Parse("https://example.test/")
	c.frontier.AddSeed(baseURL)
	tasks := c.toTasks([]base.Request{{Raw: "/conf/2024/:path*", Source: "json"}}, baseURL, 1, baseURL.String())
	if len(tasks) != 0 {
		t.Fatalf("route template should not be dispatched: %+v", tasks)
	}
	if len(results) != 1 || results[0].Kind != "route" || results[0].Confidence != "clue" {
		t.Fatalf("route template should remain visible as a clue: %+v", results)
	}
	if _, ok := c.frontier.Push("/conf/2024/:path*", baseURL); !ok {
		t.Fatal("deferred route template should not reserve its frontier URL")
	}

	for _, raw := range []string{"/dashboard/*", "/**", "/post/**", "/users/[id]", "/[...slug]"} {
		tasks := c.toTasks([]base.Request{{Raw: raw, Source: "next-rsc:model"}}, baseURL, 1, baseURL.String())
		if len(tasks) != 0 {
			t.Errorf("RSC route template should not be dispatched: %q => %+v", raw, tasks)
		}
	}

	ordinary := c.toTasks([]base.Request{
		{Raw: "/search?filter=:name", Source: "json"},
		{Raw: "/search?pattern=*", Source: "next-rsc:model"},
		{Raw: "/literal/*", Source: "a", Attribute: "href"},
		{Raw: "/rsc/literal/*", Source: "next-rsc:model", Evidence: "explicit-url-field"},
		{Raw: "/literal/[id]", Source: "next-rsc:model", Evidence: "explicit-url-field"},
	}, baseURL, 1, baseURL.String())
	if len(ordinary) != 5 {
		t.Fatalf("query wildcards and explicit links should remain schedulable: %+v", ordinary)
	}
}

func TestResponsiveSrcsetCandidateIsDeferred(t *testing.T) {
	opts := testNoProbeOptions()
	var results []Result
	opts.OnResult = func(r Result) { results = append(results, r) }
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	baseURL, _ := url.Parse("https://example.test/")
	c.frontier.AddSeed(baseURL)
	tasks := c.toTasks([]base.Request{{
		Raw: "/_next/image?url=%2Fphoto.jpg&w=320", Method: "GET", Source: "img", Attribute: "srcset",
		Confidence: "clue", Evidence: "srcset-alternative",
	}}, baseURL, 1, baseURL.String())
	if len(tasks) != 0 {
		t.Fatalf("responsive srcset alternative should not be fetched: %+v", tasks)
	}
	if len(results) != 1 || results[0].Confidence != "clue" || results[0].Evidence != "srcset-alternative" {
		t.Fatalf("candidate should remain visible in results: %+v", results)
	}
	if _, ok := c.frontier.Push("/_next/image?url=%2Fphoto.jpg&w=320", baseURL); !ok {
		t.Fatal("deferred image alternative should not reserve its frontier URL")
	}
}

func TestUntypedDataDoesNotDispatchOrReserveExplicitTargets(t *testing.T) {
	opts := testNoProbeOptions()
	opts.NoiseFilter = true
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	origin, _ := url.Parse("https://example.test/")
	c.frontier.AddSeed(origin)
	tasks := c.toTasks([]base.Request{
		{Raw: "/internal/layout", Source: "js-ast:goja", Evidence: "data-literal"},
		{Raw: "/assets/image", Source: "js-ast:treesitter", Evidence: "configuration-path"},
		{Raw: "/internal/layout", Method: "GET", Source: "js-ast:goja", Evidence: "request-call"},
		{Raw: "/genuine/route", Source: "bundle:route", Kind: "route"},
	}, origin, 1, origin.String())
	found := map[string]bool{}
	for _, task := range tasks {
		found[task.url.Path] = true
	}
	if len(tasks) != 2 || !found["/internal/layout"] || !found["/genuine/route"] {
		t.Fatalf("data clues blocked real evidence or were dispatched: %+v", tasks)
	}
	if _, ok := c.frontier.Push("/assets/image", origin); !ok {
		t.Fatal("configuration clue reserved frontier")
	}
}
