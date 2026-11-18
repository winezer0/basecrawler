package crawler

import (
	"os"
	"strings"
	"testing"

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
	apiCandidates, contentCandidates, templates := 0, 0, 0
	templateSamples := make([]string, 0, 10)
	for _, req := range got {
		if strings.HasPrefix(req.Raw, "/api/") || strings.HasPrefix(req.Raw, "/v1/") {
			apiCandidates++
		}
		if req.Confidence == "template" {
			templates++
			if len(templateSamples) < cap(templateSamples) {
				templateSamples = append(templateSamples, req.Raw)
			}
		}
		if req.Source == "sourcemap:content" {
			contentCandidates++
		}
		if strings.Contains(req.Raw, "/runtime/") {
			t.Errorf("webpack runtime leaked as a URL: %s", req.Raw)
		}
	}
	t.Logf("map bytes=%d candidates=%d API-like=%d templates=%d from sourcesContent=%d template samples=%v", len(body), len(got), apiCandidates, templates, contentCandidates, templateSamples)
	if apiCandidates < 50 {
		t.Fatalf("too few API-like candidates from embedded source: %d", apiCandidates)
	}
	if contentCandidates == 0 {
		t.Fatal("no candidates retained sourcesContent provenance")
	}
}
