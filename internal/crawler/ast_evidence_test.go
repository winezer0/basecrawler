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
		{Raw: "/src/App.js", Source: "js-ast:goja", Evidence: "request-call"},
	}, baseURL, 1, baseURL.String())

	if len(tasks) != 1 || tasks[0].url.String() != "https://example.test/src/App.js" {
		t.Fatalf("explicit request call was blocked by the earlier literal clue: %+v", tasks)
	}
	if tasks[0].deferPage {
		t.Fatalf("explicit request to the deployed path should remain a primary candidate: %+v", tasks[0])
	}
	if len(results) != 1 || results[0].Confidence != "clue" || results[0].Evidence != "literal" {
		t.Fatalf("standalone source path should be emitted as an unrequested clue: %+v", results)
	}
	if len(discoveries) != 2 {
		t.Fatalf("discovery evidence should preserve both candidate origins: %+v", discoveries)
	}
	var sawClue, sawCall bool
	for _, discovery := range discoveries {
		sawClue = sawClue || discovery.Evidence == "literal" && discovery.Confidence == "clue"
		sawCall = sawCall || discovery.Evidence == "request-call"
	}
	if !sawClue || !sawCall {
		t.Fatalf("discovery evidence lost semantic source: %+v", discoveries)
	}
}
