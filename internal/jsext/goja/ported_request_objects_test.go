package goja

import (
	"reflect"
	"testing"
)

func TestPortedFetchRequestContractsResolveImmutableESMObjectAliases(t *testing.T) {
	source := []byte(`
import { encode } from "./codec.js";
const payload = { sku: "sku-7", quantity: 1 };
const body = payload;
const headers = { "Content-Type": "application/json", "X-Trace": "trace-1" };
const options = { method: "POST", headers, body: JSON.stringify(body) };
const requestOptions = options;
const getOptions = { headers: { "X-Mode": "catalog" } };
export function loadCatalog() {
  fetch("/api/catalog?section=featured", getOptions);
  fetch("/api/checkout?mode=fast", requestOptions);
}
`)
	requests, err := Extract(source)
	if err != nil {
		t.Fatal(err)
	}
	byURL := map[string]struct {
		method     string
		query      []string
		body       []string
		headers    map[string]string
		confidence string
	}{}
	for _, request := range requests {
		byURL[request.URL] = struct {
			method     string
			query      []string
			body       []string
			headers    map[string]string
			confidence string
		}{request.Method, request.QueryParams, request.JSONBodyParams, request.Headers, request.Confidence}
	}
	get, ok := byURL["/api/catalog?section=featured"]
	if !ok {
		t.Fatalf("GET request contract missing: %+v", requests)
	}
	if get.method != "GET" || !reflect.DeepEqual(get.query, []string{"section"}) {
		t.Fatalf("GET request contract = %+v", get)
	}
	if get.headers["X-Mode"] != "catalog" {
		t.Fatalf("GET headers = %v", get.headers)
	}
	post, ok := byURL["/api/checkout?mode=fast"]
	if !ok {
		t.Fatalf("POST request contract missing: %+v", requests)
	}
	if post.method != "POST" || !reflect.DeepEqual(post.query, []string{"mode"}) {
		t.Fatalf("POST method/query = %+v", post)
	}
	if !reflect.DeepEqual(post.body, []string{"sku", "quantity"}) {
		t.Fatalf("POST JSON body parameter names = %v", post.body)
	}
	if post.headers["Content-Type"] != "application/json" || post.headers["X-Trace"] != "trace-1" {
		t.Fatalf("POST headers = %v; requests=%+v", post.headers, requests)
	}
}

func TestPortedFetchRequestObjectShadowingAndMutationRemainUnresolved(t *testing.T) {
	source := []byte(`
const options = { method: "POST", body: JSON.stringify({ secret: "x" }) };
function shadow(options) { fetch("/api/shadow", options); }
{
  const options = buildOptions();
  fetch("/api/block-shadow", options);
}
const mutable = { method: "POST", body: JSON.stringify({ value: 1 }) };
const alias = mutable;
alias.method = "PUT";
fetch("/api/mutated", mutable);
`)
	requests, err := Extract(source)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/api/shadow", "/api/block-shadow", "/api/mutated"}
	for _, raw := range want {
		var found bool
		for _, request := range requests {
			if request.URL != raw || request.Evidence != "request-call" {
				continue
			}
			found = true
			if request.Method != "" || request.Confidence != "clue" {
				t.Errorf("%s guessed a method instead of preserving a clue: %+v", raw, request)
			}
			if raw == "/api/mutated" && len(request.JSONBodyParams) != 0 {
				t.Errorf("mutated request body keys were treated as immutable: %+v", request)
			}
		}
		if !found {
			t.Errorf("unresolved request clue %s missing: %+v", raw, requests)
		}
	}
}
