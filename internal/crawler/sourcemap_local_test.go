package crawler

import (
	"context"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/winezer0/basecrawler/base"
	parse2 "github.com/winezer0/basecrawler/parse"
)

// TestDownloadedSourceMapLocalPipeline checks the exact JS configuration used
// by the crawler against a locally downloaded map. It is opt-in so normal tests
// remain hermetic and do not require the 12 MB external fixture.
func TestDownloadedSourceMapLocalPipeline(t *testing.T) {
	fixture := os.Getenv("BASECRAWLER_SOURCE_MAP_FIXTURE")
	if fixture == "" {
		t.Skip("set BASECRAWLER_SOURCE_MAP_FIXTURE to run the local map pipeline test")
	}
	body, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}

	limits := &base.LimitReport{}
	opts := DefaultOptions()
	got := parse2.ParseSourceMapWithOptionsAndLimits(body, opts.parseOptions(limits), limits)
	apiCandidates, contentCandidates, templates, apiTemplates, literalCandidates := 0, 0, 0, 0, 0
	templateSamples := make([]string, 0, 10)
	for _, req := range got {
		apiLike := sourceMapTestAPILike(req.Raw)
		if apiLike {
			apiCandidates++
		}
		if req.Confidence == "template" {
			templates++
			if apiLike {
				apiTemplates++
			}
			if apiLike && len(templateSamples) < cap(templateSamples) {
				templateSamples = append(templateSamples, req.Raw)
			}
		}
		if req.Source == "sourcemap:content" {
			contentCandidates++
		}
		if req.Attribute == "api-literal" {
			literalCandidates++
		}
		if strings.Contains(req.Raw, "/runtime/") {
			t.Errorf("webpack runtime leaked as a URL: %s", req.Raw)
		}
	}
	t.Logf("map bytes=%d candidates=%d API-like=%d API templates=%d all templates=%d literal supplement=%d from sourcesContent=%d template samples=%v", len(body), len(got), apiCandidates, apiTemplates, templates, literalCandidates, contentCandidates, templateSamples)
	if apiCandidates <= 164 {
		t.Fatalf("API-like candidates did not improve over the AST-only local baseline (164): %d", apiCandidates)
	}
	if contentCandidates == 0 {
		t.Fatal("no candidates retained sourcesContent provenance")
	}
	if literalCandidates == 0 {
		t.Fatal("no API literals were recovered from sourcesContent")
	}
	if apiTemplates == 0 {
		t.Fatal("no dynamic API templates were retained")
	}
}

func sourceMapTestAPILike(raw string) bool {
	if raw == "/api" || strings.HasPrefix(raw, "/api/") || strings.HasPrefix(raw, "/api?") {
		return true
	}
	if len(raw) < 3 || raw[0] != '/' || (raw[1] != 'v' && raw[1] != 'V') || raw[2] < '0' || raw[2] > '9' {
		return false
	}
	i := 2
	for i < len(raw) && raw[i] >= '0' && raw[i] <= '9' {
		i++
	}
	return i > 2 && (i == len(raw) || raw[i] == '/' || raw[i] == '?')
}

// TestLiveSourceMapURL is opt-in: set BASECRAWLER_SOURCE_MAP_URL to verify the
// real crawler against a live source map. It fetches only the seed map and
// reports discovered API candidates without writing output files.
func TestLiveSourceMapURL(t *testing.T) {
	seed := strings.TrimSpace(os.Getenv("BASECRAWLER_SOURCE_MAP_URL"))
	if seed == "" {
		t.Skip("set BASECRAWLER_SOURCE_MAP_URL to run the live source map test")
	}

	opts := DefaultOptions()
	opts.MaxDepth = 0
	opts.MaxURLs = 1
	opts.MaxSeen = 5000
	opts.Concurrency = 1
	opts.PerHostConcurrency = 1
	opts.Timeout = 30 * time.Second
	opts.MaxBodySize = 16 << 20
	opts.Retries = 0
	opts.Proxy = strings.TrimSpace(os.Getenv("BASECRAWLER_TEST_PROXY"))
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FollowLLMS = false
	opts.ProbeOpenAPI = false
	opts.FuzzPaths = false
	opts.RouteExpand = false

	var discoveries []Result
	opts.OnDiscovery = func(result Result) {
		discoveries = append(discoveries, result)
	}

	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	started := time.Now()
	results, err := c.Crawl(ctx, seed)
	elapsed := time.Since(started)
	if err != nil {
		t.Fatalf("live crawl failed: %v", err)
	}
	fetchedRequests, seedOK := 0, false
	for _, result := range results {
		if result.StatusCode != 0 {
			fetchedRequests++
		}
		if result.URL == seed && result.StatusCode == 200 {
			seedOK = true
		}
	}
	if !seedOK || fetchedRequests != 1 {
		t.Fatalf("expected only the seed map to be fetched with HTTP 200; fetched=%d seedOK=%t results=%d", fetchedRequests, seedOK, len(results))
	}

	apiCandidates, templates, mapCandidates := 0, 0, 0
	samples := make([]string, 0, 12)
	for _, result := range discoveries {
		if result.Source != "sourcemap:content" {
			continue
		}
		mapCandidates++
		u, parseErr := url.Parse(result.URL)
		if parseErr != nil || !sourceMapTestAPILike(u.Path) {
			continue
		}
		apiCandidates++
		if result.Confidence == "template" {
			templates++
		}
		if len(samples) < cap(samples) {
			samples = append(samples, result.URL)
		}
	}
	t.Logf("live seed=%s status=200 elapsed=%s fetched=%d results=%d discoveries=%d sourceMapCandidates=%d API-like=%d templates=%d samples=%v", seed, elapsed.Round(time.Millisecond), fetchedRequests, len(results), len(discoveries), mapCandidates, apiCandidates, templates, samples)
	minimum := 50
	if raw := strings.TrimSpace(os.Getenv("BASECRAWLER_SOURCE_MAP_MIN_API_CANDIDATES")); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed < 1 {
			t.Fatalf("BASECRAWLER_SOURCE_MAP_MIN_API_CANDIDATES must be a positive integer, got %q", raw)
		}
		minimum = parsed
	}
	if apiCandidates < minimum {
		t.Fatalf("too few API-like candidates found from the live map: got %d, want at least %d", apiCandidates, minimum)
	}
}
