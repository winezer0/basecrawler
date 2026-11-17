package goja

import "testing"

func TestSymbolKeysDoNotBecomeURLs(t *testing.T) {
	rows, err := Extract([]byte("Symbol.for(`react.element`);Symbol.for('/registry/key');fetch('react.element');fetch('/registry/key');fetch('/api/keep');"))
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, row := range rows {
		counts[row.URL]++
		if row.Method != "GET" {
			t.Fatalf("symbol key leaked: %+v", row)
		}
	}
	for _, path := range []string{"react.element", "/registry/key", "/api/keep"} {
		if counts[path] != 1 {
			t.Fatalf("valid request lost: %s %+v", path, rows)
		}
	}
	rows, err = Extract([]byte("Symbol.for(`react.element`);Symbol.for('/registry/key');"))
	if err != nil || len(rows) != 0 {
		t.Fatalf("symbol-only literals emitted: %+v %v", rows, err)
	}
}
