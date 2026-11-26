package testfill

import (
	"testing"

	"github.com/winezer0/basecrawler"
)

func TestObservedRuntimePayloadIsNotReplacedByGeneratedValues(t *testing.T) {
	body := `{"action":"click","proof":"actual-response-token"}`
	results := []basecrawler.Result{{URL: "https://example.test/submit", Method: "POST", Confidence: "interface",
		Evidence: "executed-request-call", Source: "js-exec:request", RequestBody: &body,
		Headers:        map[string]string{"Content-Type": "application/json", "X-Proof": "actual-response-token"},
		JSONBodyParams: []string{"action", "proof"}}}
	requests := GenerateRequests(results, Config{CasesPerInterface: 3})
	if len(requests) != 1 || requests[0].Body != body || requests[0].Headers["X-Proof"] != "actual-response-token" {
		t.Fatalf("requests=%+v", requests)
	}
}

func TestAnonymousWholePathIsUnresolvedButAnchoredAndNamedTemplatesRemain(t *testing.T) {
	for _, raw := range []string{"https://example.test/EXPR", "https://example.test/EXPR/EXPR"} {
		requests := GenerateRequests([]basecrawler.Result{{URL: raw, Method: "POST", Confidence: "template", Source: "js-ast:goja", Evidence: "request-call"}}, Config{})
		if len(requests) != 1 || requests[0].UnresolvedReason == "" {
			t.Fatalf("unbound path was guessed: %+v", requests)
		}
	}
	for _, raw := range []string{"https://example.test/api/users/EXPR", "https://example.test/{slug}"} {
		requests := GenerateRequests([]basecrawler.Result{{URL: raw, Method: "GET", Confidence: "template", Source: "js-ast:goja", Evidence: "request-call"}}, Config{})
		if len(requests) != 3 || requests[0].UnresolvedReason != "" {
			t.Fatalf("supported template regressed: %+v", requests)
		}
	}
}
