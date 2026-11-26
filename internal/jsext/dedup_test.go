package jsext

import "testing"

func TestDedupPreservesRequestContracts(t *testing.T) {
	rows := []Request{
		{URL: "/api/items", Method: "GET"},
		{URL: "/api/items", Method: "POST", BodyParams: []string{"name"}},
		{URL: "/api/items", Method: "DELETE"},
		{URL: "/api/items", Method: "POST", BodyParams: []string{"name", "type"}},
		{URL: "/api/items", Method: "POST", BodyParams: []string{"type", "name"}},
	}
	if got := Dedup(rows); len(got) != 4 {
		t.Fatalf("lost contract or duplicated key order: %+v", got)
	}
}

func TestDedupIncludesURLQueryParameterNames(t *testing.T) {
	got := Dedup([]Request{{
		URL:         "/api/search?q=EXPR&page=2&EXPR=ignored",
		Method:      "GET",
		QueryParams: []string{"page", "filter"},
	}})
	if len(got) != 1 {
		t.Fatalf("got %d requests, want 1: %+v", len(got), got)
	}
	want := []string{"q", "page", "filter"}
	if len(got[0].QueryParams) != len(want) {
		t.Fatalf("query params = %v, want %v", got[0].QueryParams, want)
	}
	for i := range want {
		if got[0].QueryParams[i] != want[i] {
			t.Fatalf("query params = %v, want %v", got[0].QueryParams, want)
		}
	}
}
