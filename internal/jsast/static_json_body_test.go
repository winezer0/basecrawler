package jsast

import (
	"testing"

	"github.com/winezer0/basecrawler/base"
)

func TestStaticJSONBodyAdapterPreservesDistinctContracts(t *testing.T) {
	rows, ok := Auto(`fetch('/submit',{method:'POST',body:JSON.stringify({query:'blue'})});fetch('/submit',{method:'POST',body:JSON.stringify({query:'green'})});`)
	if !ok {
		t.Fatal("parser failed")
	}
	bodies := map[string]bool{}
	for _, r := range dedupRequests(rows) {
		if r.Raw == "/submit" && r.Method == "POST" && r.StaticRequestBody != nil {
			if r.RequestBody != nil || r.Evidence != "request-call" {
				t.Fatalf("static evidence promoted: %+v", r)
			}
			bodies[*r.StaticRequestBody] = true
		}
	}
	if len(bodies) != 2 || !bodies[`{"query":"blue"}`] || !bodies[`{"query":"green"}`] {
		t.Fatalf("different values collapsed: %v", bodies)
	}
	value := `{"query":"blue"}`
	a := base.Request{StaticRequestBody: &value}
	if requestContractSubset(a, base.Request{}) {
		t.Fatal("static body was ignored during subset merging")
	}
}
