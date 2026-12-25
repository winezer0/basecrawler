package goja

import "testing"

func TestRequestContractsFollowImmutableObjectAliases(t *testing.T) {
	src := []byte(`
const payload = {query: "blue", filters: {active: true}};
const headers = {"Content-Type": "application/json", "X-Request-Context": "search"};
const options = {method: "POST", headers, body: JSON.stringify(payload)};
fetch("/api/search", options);
`)
	requests, err := Extract(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range requests {
		if request.URL != "/api/search" {
			continue
		}
		if request.Method != "POST" {
			t.Errorf("method = %q, want POST", request.Method)
		}
		if len(request.JSONBodyParams) != 2 || request.JSONBodyParams[0] != "query" || request.JSONBodyParams[1] != "filters" {
			t.Errorf("JSON body parameters = %v, want [query filters]", request.JSONBodyParams)
		}
		if request.Headers["Content-Type"] != "application/json" || request.Headers["X-Request-Context"] != "search" {
			t.Errorf("headers = %v, want statically resolved request headers", request.Headers)
		}
		return
	}
	t.Fatalf("request contract not extracted: %+v", requests)
}

func TestRequestContractsDoNotFollowMutableObjectAliases(t *testing.T) {
	src := []byte(`
const options = {method: "POST", body: JSON.stringify({query: "blue"})};
options.method = "GET";
fetch("/api/search", options);
`)
	requests, err := Extract(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range requests {
		if request.URL == "/api/search" && (request.Method != "" || request.Confidence != "clue" || len(request.JSONBodyParams) != 0) {
			t.Fatalf("mutable options were guessed: %+v", request)
		}
	}
}
