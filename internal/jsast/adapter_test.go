package jsast

import (
	"reflect"
	"testing"

	"github.com/winezer0/basecrawler/base"
)

func TestAutoPreservesCompatibleFetchRequestContractAcrossEngines(t *testing.T) {
	source := `import { encode } from "./codec.js";
const payload = { sku: "sku-7", quantity: 1 };
const headers = { "Content-Type": "application/json", "X-Trace": "trace-1" };
const options = { method: "POST", headers, body: JSON.stringify(payload) };
const alias = options;
fetch("/api/checkout?mode=fast", alias);`
	requests, ok := Auto(source)
	if !ok {
		t.Fatal("Auto did not parse ESM source")
	}
	var found []base.Request
	for _, request := range requests {
		if request.Raw == "/api/checkout?mode=fast" && request.Method == "POST" && request.Evidence == "request-call" {
			found = append(found, request)
		}
	}
	if len(found) != 1 {
		t.Fatalf("POST request candidates = %+v, want one merged contract", found)
	}
	wantParams := []string{"mode"}
	if !reflect.DeepEqual(found[0].Params, wantParams) {
		t.Fatalf("query parameters = %v, want %v", found[0].Params, wantParams)
	}
	if !reflect.DeepEqual(found[0].JSONBodyParams, []string{"sku", "quantity"}) {
		t.Fatalf("JSON body parameters = %v", found[0].JSONBodyParams)
	}
	if found[0].Headers["Content-Type"] != "application/json" || found[0].Headers["X-Trace"] != "trace-1" {
		t.Fatalf("request headers = %v", found[0].Headers)
	}
}

func TestDedupRequestsMergesOnlySubsetContracts(t *testing.T) {
	requests := []base.Request{
		{Raw: "/api/a", Method: "POST", Evidence: "request-call", Confidence: "certain"},
		{Raw: "/api/a", Method: "POST", Evidence: "request-call", Confidence: "certain", Params: []string{"q"}, JSONBodyParams: []string{"id"}, Headers: map[string]string{"Content-Type": "application/json"}},
		{Raw: "/api/b", Method: "POST", Evidence: "request-call", Confidence: "certain", Headers: map[string]string{"X-Mode": "a"}},
		{Raw: "/api/b", Method: "POST", Evidence: "request-call", Confidence: "certain", Headers: map[string]string{"X-Mode": "b"}},
	}
	got := dedupRequests(requests)
	if len(got) != 3 {
		t.Fatalf("deduped candidates = %+v, want one enriched /api/a and two conflicting /api/b contracts", got)
	}
	if !reflect.DeepEqual(got[0].Params, []string{"q"}) || !reflect.DeepEqual(got[0].JSONBodyParams, []string{"id"}) || got[0].Headers["Content-Type"] != "application/json" {
		t.Fatalf("compatible evidence was not merged: %+v", got[0])
	}
}
