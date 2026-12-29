package testfill

import (
	"testing"

	"github.com/winezer0/basecrawler"
)

func TestObservedBodyResolvesIncompleteStaticVariants(t *testing.T) {
	for _, form := range []bool{false, true} {
		body, contentType := `{"query":"blue","limit":2}`, "application/json"
		if form {
			body, contentType = "name=Ada&name=Second&category=books", "application/x-www-form-urlencoded;charset=UTF-8"
		}
		observed := basecrawler.Result{URL: "https://example.test/form", Method: "POST", Source: "js-exec:request", Evidence: "executed-request-call", RequestBody: &body, Headers: map[string]string{"content-type": contentType, "x-proof": "actual"}}
		candidate := basecrawler.Result{URL: observed.URL, Method: "POST", Source: "js-ast:goja", Evidence: "request-call", Confidence: "interface"}
		if !form {
			candidate.JSONBodyParams = []string{"query", "limit"}
			candidate.Headers = map[string]string{"Content-Type": contentType}
		}
		requests := GenerateRequests([]basecrawler.Result{candidate, candidate, observed, observed}, Config{})
		if len(requests) != 1 || requests[0].Body != body || requests[0].Headers["x-proof"] != "actual" {
			t.Fatalf("form=%v requests=%+v", form, requests)
		}
	}
}

func TestObservedBodyKeepsDistinctContracts(t *testing.T) {
	body := `{"query":"blue"}`
	observed := basecrawler.Result{URL: "https://example.test/form", Method: "POST", Source: "js-exec:request", Evidence: "executed-request-call", RequestBody: &body, Headers: map[string]string{"content-type": "application/json"}}
	cases := []basecrawler.Result{
		{URL: observed.URL, Method: "POST", Source: "js-ast:goja", JSONBodyParams: []string{"additional"}},
		{URL: observed.URL + "?mode=other", Method: "POST", Source: "js-ast:goja"},
		{URL: observed.URL, Method: "PATCH", Source: "js-ast:goja"},
		{URL: observed.URL, Method: "POST", Source: "js-ast:goja", Headers: map[string]string{"X-Mode": "other"}},
		{URL: observed.URL, Method: "POST", Source: "form", Params: []string{"query"}},
	}
	for _, candidate := range cases {
		if rows := preferObservedBodies([]basecrawler.Result{candidate, observed}); len(rows) != 2 {
			t.Fatalf("lost contract %+v", candidate)
		}
	}
	unknown := observed
	unknown.RequestBody = nil
	if rows := preferObservedBodies([]basecrawler.Result{cases[0], unknown}); len(rows) != 2 {
		t.Fatal("unknown body was treated as observed")
	}
}
