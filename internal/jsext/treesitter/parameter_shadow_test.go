package treesitter

import (
	"strings"
	"testing"
)

func TestParametersShadowOuterConstants(t *testing.T) {
	for _, src := range []string{
		"const e='wrong'; function f(e){fetch(`/api/${e}/metadata.json`)}",
		"const e='wrong'; const f=e=>fetch(`/api/${e}/metadata.json`)",
		"const e='wrong'; class Client{load(e){return fetch(`/api/${e}/metadata.json`)}}",
	} {
		rows, err := Extract([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, r := range rows {
			if strings.Contains(r.URL, "/api/wrong/") {
				t.Fatalf("parameter resolved from outer scope: %+v", r)
			}
			if r.URL == "/api/EXPR/metadata.json" {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing unresolved request: %+v", rows)
		}
	}
}
