package main

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/winezer0/basecrawler"
)

func TestSimilarFilterKeepsDistinctFixedPaths(t *testing.T) {
	for _, pattern := range []string{"https://x/script-%d.js", "https://x/api/actions/action-%d", "https://x/pages/page-%d", "https://x/users/%d"} {
		t.Run(pattern, func(t *testing.T) {
			f, err := newSimilarFilter()
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			for i := 0; i < 32; i++ {
				r := basecrawler.Result{URL: fmt.Sprintf(pattern, i), Method: "GET", StatusCode: 200}
				if !f.AllowResult(r) {
					t.Fatalf("distinct path was hidden: %s", r.URL)
				}
			}
		})
	}
}

func TestSimilarFilterCanonicalHeadersAndQueryVariants(t *testing.T) {
	f, err := newSimilarFilter()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	first := basecrawler.Result{URL: "https://x/items?v=1&q=blue", Method: "GET", Source: "script", Headers: map[string]string{"X-Mode": "preview"}, Params: []string{"v", "q", "q"}}
	if !f.AllowResult(first) {
		t.Fatal("first result rejected")
	}
	var reason, covered string
	f.onDrop = func(raw, previous, why string) { covered, reason = previous, why }
	other := first
	other.URL = "https://x/items?q=green&v=2"
	other.Headers = map[string]string{"x-mode": "preview"}
	other.Params = []string{"q", "v"}
	if f.AllowResult(other) || reason != "query_value_variant" || covered != first.URL {
		t.Fatalf("query variant not explained: reason=%q covered=%q", reason, covered)
	}
	other.Headers = map[string]string{"x-mode": "production"}
	if !f.AllowResult(other) {
		t.Fatal("different authored header was discarded")
	}
	if first.URL != "https://x/items?v=1&q=blue" || !reflect.DeepEqual(first.Params, []string{"v", "q", "q"}) || !reflect.DeepEqual(first.Headers, map[string]string{"X-Mode": "preview"}) {
		t.Fatal("comparison mutated original evidence")
	}
}

func TestSimilarFilterPreservesQueryMultiplicityAndUnknownMethods(t *testing.T) {
	f, _ := newSimilarFilter()
	defer f.Close()
	for _, row := range []basecrawler.Result{
		{URL: "https://x/items?q=one", Method: "GET"},
		{URL: "https://x/items?q=one&q=two", Method: "GET"},
		{URL: "https://x/items?q=one"},
		{URL: "https://x/items"},
		{URL: "https://x/items?"},
	} {
		if !f.AllowResult(row) {
			t.Fatalf("distinct URL or contract was merged: %+v", row)
		}
	}
}

func TestSimilarFilterFailsOpenOnAmbiguousHeaderAliases(t *testing.T) {
	f, _ := newSimilarFilter()
	defer f.Close()
	r := basecrawler.Result{URL: "https://x/items", Method: "GET", Headers: map[string]string{"X-Mode": "a", "x-mode": "b"}}
	if !f.AllowResult(r) || !f.AllowResult(r) {
		t.Fatal("ambiguous evidence must fail open")
	}
}

func TestSimilarFilterKeepsResultEvidence(t *testing.T) {
	bodyA, bodyB, empty := `{"q":"blue"}`, `{"q":"green"}`, ""
	base := basecrawler.Result{URL: "https://x/api/items?q=blue", Method: "POST", Source: "form", Referer: "https://x/", RequestBody: &bodyA}
	cases := map[string]func(*basecrawler.Result){
		"response":       func(r *basecrawler.Result) { r.StatusCode = 200 },
		"unauthorized":   func(r *basecrawler.Result) { r.StatusCode = 401 },
		"forbidden":      func(r *basecrawler.Result) { r.StatusCode = 403 },
		"method_denied":  func(r *basecrawler.Result) { r.StatusCode = 405 },
		"method":         func(r *basecrawler.Result) { r.Method = "GET" },
		"source":         func(r *basecrawler.Result) { r.Source = "js-exec:fetch" },
		"parent":         func(r *basecrawler.Result) { r.Referer = "https://x/other" },
		"body":           func(r *basecrawler.Result) { r.RequestBody = &bodyB },
		"empty_body":     func(r *basecrawler.Result) { r.RequestBody = &empty },
		"missing_body":   func(r *basecrawler.Result) { r.RequestBody = nil },
		"static_body":    func(r *basecrawler.Result) { r.StaticRequestBody = &bodyB },
		"headers":        func(r *basecrawler.Result) { r.Headers = map[string]string{"X-Mode": "preview"} },
		"confidence":     func(r *basecrawler.Result) { r.Confidence = "clue" },
		"conditional":    func(r *basecrawler.Result) { r.Conditional = true },
		"body_fields":    func(r *basecrawler.Result) { r.JSONBodyParams = []string{"q"} },
		"query_contract": func(r *basecrawler.Result) { r.Params = []string{"page"} },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			f, err := newSimilarFilter()
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if !f.AllowResult(base) {
				t.Fatal("first result rejected")
			}
			other := base
			change(&other)
			if !f.AllowResult(other) {
				t.Fatal("distinct evidence was hidden")
			}
			if f.AllowResult(other) {
				t.Fatal("identical result was not deduplicated")
			}
		})
	}
}
