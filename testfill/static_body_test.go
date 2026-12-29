package testfill

import (
	"strings"
	"testing"

	"github.com/winezer0/basecrawler"
)

func TestStaticJSONContractDoesNotEnterObservedReplay(t *testing.T) {
	static := `{"query":"static-proof-must-not-be-observed"}`
	r := basecrawler.Result{URL: "https://example.test/submit", Method: "POST", Confidence: "interface",
		Source: "js-ast:goja", Evidence: "request-call", StaticRequestBody: &static, JSONBodyParams: []string{"query"}}
	for _, request := range GenerateRequests([]basecrawler.Result{r}, Config{CasesPerInterface: 1}) {
		if request.Body == static || request.Evidence == "executed-request-call" {
			t.Fatalf("static payload promoted to execution: %+v", request)
		}
		for _, note := range request.Notes {
			if strings.Contains(note, "Observed runtime") {
				t.Fatalf("misleading observed-body note: %+v", request)
			}
		}
	}
}
