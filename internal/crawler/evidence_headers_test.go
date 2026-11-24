package crawler

import (
	"net/url"
	"testing"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/fetcher"
)

func TestDiscoveryKeepsDistinctHeaderContextsBeforeDispatchDeduplication(t *testing.T) {
	var rows []Result
	opts := testNoProbeOptions()
	opts.OnDiscovery = func(row Result) { rows = append(rows, row) }
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://example.test/page")
	c.frontier.AddSeed(u)
	request := base.Request{Raw: "/api/item?q=a%2Bb", Method: "GET", Source: "js-exec:request", Evidence: "executed-request-call", Headers: map[string]string{"X-Context": "one"}}
	c.recordDiscovery(request, u, 1, "https://example.test/page#bootstrap")
	c.recordDiscovery(request, u, 1, "https://example.test/page#bootstrap")
	request.Headers["X-Context"] = "two"
	c.recordDiscovery(request, u, 1, "https://example.test/page#bootstrap")
	request.Source, request.Evidence = "js-ast:goja", "request-call"
	c.recordDiscovery(request, u, 1, "https://example.test/page#bootstrap")
	if len(rows) != 3 || rows[0].Headers["X-Context"] != "one" || rows[1].Headers["X-Context"] != "two" || rows[2].Source != "js-ast:goja" {
		t.Fatalf("evidence contexts lost: %+v", rows)
	}
	for _, row := range rows {
		if row.StatusCode != 0 || row.URL != "https://example.test/api/item?q=a%2Bb" {
			t.Fatalf("invalid discovery: %+v", row)
		}
	}
}

func TestAttemptsKeepSameURLWithDistinctAuthoredHeaders(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://example.test/api/item")
	for _, value := range []string{"one", "two"} {
		input := task{url: u, method: "GET", headers: map[string]string{"X-Context": value}}
		c.beginRequest(input)
		c.finishRequest(input, &fetcher.Response{URL: u, StatusCode: 200}, nil)
	}
	rows := c.Completion().Requests
	if len(rows) != 2 || rows[0].AuthoredHeaders["X-Context"] == rows[1].AuthoredHeaders["X-Context"] || rows[0].StatusCode != 200 || rows[1].StatusCode != 200 {
		t.Fatalf("lost request variants: %+v", rows)
	}
}

func TestAttemptAuthoredHeadersAreSnapshotsNotWireClaims(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://example.test/api/item?q=a%2Bb")
	input := task{url: u, method: "GET", source: "js-ast:goja", evidence: "request-call", headers: map[string]string{"X-Context": "one"}}
	c.beginRequest(input)
	input.headers["X-Context"] = "two"
	first := c.Completion().Requests
	if len(first) != 1 || first[0].AuthoredHeaders["X-Context"] != "one" || len(first[0].ProtocolHeaders) != 0 || first[0].StatusCode != 0 {
		t.Fatalf("invalid attempt: %+v", first)
	}
	first[0].AuthoredHeaders["X-Context"] = "modified externally"
	if c.Completion().Requests[0].AuthoredHeaders["X-Context"] != "one" {
		t.Fatal("returned headers mutate crawler state")
	}
}
