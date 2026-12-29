package goja

import (
	"reflect"
	"testing"
)

func TestSearchParamsBodyKeys(t *testing.T) {
	tests := []struct {
		name, source string
		want         []string
	}{
		{"direct", `fetch('/form',{method:'POST',body:new URLSearchParams({term:'green',limit:'3'})})`, []string{"term", "limit"}},
		{"serialized", `fetch('/form',{method:'POST',body:new URLSearchParams({term:'green',limit:'3'}).toString()})`, []string{"term", "limit"}},
		{"unchanged locals", `const fields={term:'green',limit:'3'};const body=new URLSearchParams(fields);fetch('/form',{method:'POST',body:body.toString()})`, []string{"term", "limit"}},
		{"shorthand", `fetch('/form',{method:'PUT',body:new URLSearchParams({term,limit}).toString()})`, []string{"term", "limit"}},
		{"prototype setter", `fetch('/form',{method:'POST',body:new URLSearchParams({__proto__:null,term:'x'})})`, []string{"term"}},
		{"shadowed constructor", `function run(URLSearchParams){fetch('/form',{method:'POST',body:new URLSearchParams({fake:'x'})})}`, nil},
		{"local constructor", `const URLSearchParams=custom;fetch('/form',{method:'POST',body:new URLSearchParams({fake:'x'})})`, nil},
		{"dynamic key", `fetch('/form',{method:'POST',body:new URLSearchParams({[key]:'x'})})`, nil},
		{"spread", `fetch('/form',{method:'POST',body:new URLSearchParams({...unknown,term:'x'})})`, nil},
		{"getter", `fetch('/form',{method:'POST',body:new URLSearchParams({get term(){return 'x'}})})`, nil},
		{"mutated record", `const fields={term:'x'};fields.term='y';fetch('/form',{method:'POST',body:new URLSearchParams(fields)})`, nil},
		{"mutated instance", `const body=new URLSearchParams({term:'x'});body.set('extra','x');fetch('/form',{method:'POST',body})`, nil},
		{"custom serialization", `fetch('/form',{method:'POST',body:custom({fake:'x'}).toString()})`, nil},
		{"overridden instance", `const body=new URLSearchParams({fake:'x'});body.toString=()=>'';fetch('/form',{method:'POST',body:body.toString()})`, nil},
		{"get body", `fetch('/form',{body:new URLSearchParams({fake:'x'})})`, nil},
		{"head body", `fetch('/form',{method:'HEAD',body:new URLSearchParams({fake:'x'})})`, nil},
		{"unused", `const unused=new URLSearchParams({fake:'x'});fetch('/form',{method:'POST'});// fetch('/form',{method:'POST',body:new URLSearchParams({ghost:'x'})})`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requests, err := Extract([]byte(tt.source))
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, r := range requests {
				if r.URL != "/form" || r.Evidence != "request-call" {
					continue
				}
				found = true
				if !reflect.DeepEqual(r.BodyParams, tt.want) || len(r.QueryParams) != 0 || len(r.JSONBodyParams) != 0 {
					t.Fatalf("body=%v query=%v json=%v; want body %v only", r.BodyParams, r.QueryParams, r.JSONBodyParams, tt.want)
				}
			}
			if !found {
				t.Fatal("missing request evidence")
			}
		})
	}
}

func TestSearchParamsSeparateRequestContracts(t *testing.T) {
	requests, err := Extract([]byte(`
fetch('/one?q=x',{method:'POST',body:new URLSearchParams({term:'a'}).toString()});
fetch('/two',{method:'POST',body:new URLSearchParams({term:'b',limit:'2'})});`))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, r := range requests {
		if r.Evidence == "request-call" {
			got[r.URL] = r.BodyParams
		}
	}
	want := map[string][]string{"/one?q=x": {"term"}, "/two": {"term", "limit"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("contracts = %v, want %v", got, want)
	}
}
