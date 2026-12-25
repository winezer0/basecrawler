package main

import (
	"testing"

	"github.com/winezer0/basecrawler"
)

func TestSimilarFilterPreservesURLQueryContracts(t *testing.T) {
	for _, queryFirst := range []bool{false, true} {
		name := "plain_first"
		if queryFirst {
			name = "query_first"
		}
		t.Run(name, func(t *testing.T) {
			f, err := newSimilarFilter()
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			rows := []basecrawler.Result{
				{URL: "https://x/assets/shared.js", Method: "GET", Source: "script"},
				{URL: "https://x/assets/shared.js?v=build123&mode=module", Method: "GET", Source: "script"},
			}
			if queryFirst {
				rows[0], rows[1] = rows[1], rows[0]
			}
			for _, row := range rows {
				if !f.AllowResult(row) {
					t.Fatalf("explicit query contract was lost: %+v", row)
				}
				if f.AllowResult(row) {
					t.Fatalf("duplicate contract was allowed: %+v", row)
				}
			}
			// Equivalent query-name annotations do not change the result contract.
			annotated := basecrawler.Result{URL: "https://x/assets/shared.js?v=build456&mode=module", Method: "GET", Params: []string{"v", "mode", "v"}, Source: "script"}
			if f.AllowResult(annotated) {
				t.Fatal("same parameter names with different values or metadata must still collapse under --fsu")
			}
			for _, raw := range []string{
				"https://x/assets/shared.js?v=build123",
				"https://x/assets/shared.js?mode=module",
				"https://x/assets/shared.js?debug",
			} {
				if !f.AllowResult(basecrawler.Result{URL: raw, Method: "GET"}) {
					t.Errorf("distinct query parameter set was filtered: %s", raw)
				}
			}
		})
	}
}

func TestSimilarFilterPreservesInterfaceContracts(t *testing.T) {
	f, err := newSimilarFilter()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows := []basecrawler.Result{
		{URL: "https://x/api/items", Method: "GET"},
		{URL: "https://x/api/items", Method: "POST", JSONBodyParams: []string{"name"}},
		{URL: "https://x/api/items", Method: "DELETE"},
		{URL: "https://x/api/items", Method: "POST", JSONBodyParams: []string{"name", "type"}},
	}
	for _, r := range rows {
		if !f.AllowResult(r) {
			t.Fatalf("distinct contract filtered: %+v", r)
		}
		if f.AllowResult(r) {
			t.Fatalf("duplicate contract allowed: %+v", r)
		}
	}
}

// TestSimilarFilterFailOpen 验证非法 URL fail-open 放行。
func TestSimilarFilterFailOpen(t *testing.T) {
	f, err := newSimilarFilter()
	if err != nil {
		t.Fatalf("newSimilarFilter: %v", err)
	}
	defer f.Close()
	if !f.Allow("://bad url") {
		t.Error("非法 URL 应 fail-open 放行")
	}
	// 非法 URL 不产生丢弃（fail-open 语义）
	if f.dropped != 0 {
		t.Errorf("非法 URL 不应计入丢弃，dropped=%d", f.dropped)
	}
}

func TestSimilarFilterResultFailsOpenOnMalformedURLOrQuery(t *testing.T) {
	for _, raw := range []string{"https://x/%zz", "https://x/api?v=%zz"} {
		t.Run(raw, func(t *testing.T) {
			f, err := newSimilarFilter()
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if !f.AllowResult(basecrawler.Result{URL: raw, Method: "GET"}) {
				t.Fatal("failed query interpretation must not discard a result")
			}
			if f.allowed != 1 || f.dropped != 0 {
				t.Fatalf("invalid fail-open accounting: allowed=%d dropped=%d", f.allowed, f.dropped)
			}
		})
	}
}
