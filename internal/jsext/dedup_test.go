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
