package goja

import (
	"reflect"
	"testing"
)

func TestSearchParamsLocalMutations(t *testing.T) {
	tests := []struct {
		name, src string
		want      []string
	}{
		{"set", `const form=new URLSearchParams();form.set('name','Ada');form.set('category','books');fetch('/form',{method:'POST',body:form});`, []string{"name", "category"}},
		{"append serialized", `const form=new URLSearchParams();form.append('tag','one');form.append('tag','two');form.set('limit',3);fetch('/form',{method:'POST',body:form.toString()});`, []string{"tag", "limit"}},
		{"function", `async function send(){const form=new URLSearchParams();form.set('name','Ada');await fetch('/form',{method:'POST',body:form});}`, []string{"name"}},
		{"branch", `const form=new URLSearchParams();if(flag)form.set('fake','x');fetch('/form',{method:'POST',body:form});`, nil},
		{"conditional request", `const form=new URLSearchParams();form.set('fake','x');flag&&fetch('/form',{method:'POST',body:form});`, nil},
		{"loop", `for(let i=0;i<2;i++){const form=new URLSearchParams();form.set('fake','x');fetch('/form',{method:'POST',body:form});}`, nil},
		{"alias", `const form=new URLSearchParams();const alias=form;form.set('fake','x');fetch('/form',{method:'POST',body:form});`, nil},
		{"escape", `const form=new URLSearchParams();consume(form);form.set('fake','x');fetch('/form',{method:'POST',body:form});`, nil},
		{"reassignment", `let form=new URLSearchParams();form=other;form.set('fake','x');fetch('/form',{method:'POST',body:form});`, nil},
		{"shadow", `function send(URLSearchParams){const form=new URLSearchParams();form.set('fake','x');fetch('/form',{method:'POST',body:form});}`, nil},
		{"dynamic key", `const form=new URLSearchParams();form.set(key,'x');fetch('/form',{method:'POST',body:form});`, nil},
		{"coercion", `const form=new URLSearchParams();form.set('fake',unknown);fetch('/form',{method:'POST',body:form});`, nil},
		{"future escape", `const form=new URLSearchParams();form.set('fake','x');fetch('/form',{method:'POST',body:form});consume(form);`, nil},
		{"overridden method", `const form=new URLSearchParams();form.set=other;form.set('fake','x');fetch('/form',{method:'POST',body:form});`, nil},
		{"prototype override", `URLSearchParams.prototype.set=other;const form=new URLSearchParams();form.set('fake','x');fetch('/form',{method:'POST',body:form});`, nil},
		{"define property", `Object.defineProperty(URLSearchParams.prototype,'set',{value:other});const form=new URLSearchParams();form.set('fake','x');fetch('/form',{method:'POST',body:form});`, nil},
		{"global bracket", `globalThis['URLSearchParams']=other;const form=new URLSearchParams();form.set('fake','x');fetch('/form',{method:'POST',body:form});`, nil},
		{"get body", `const form=new URLSearchParams();form.set('fake','x');fetch('/form',{body:form});`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, err := Extract([]byte(tt.src))
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, r := range rows {
				if r.URL == "/form" && r.Evidence == "request-call" {
					found = true
					if !reflect.DeepEqual(r.BodyParams, tt.want) || len(r.JSONBodyParams) != 0 || len(r.QueryParams) != 0 {
						t.Fatalf("request=%+v want=%v", r, tt.want)
					}
				}
			}
			if !found {
				t.Fatal("missing request")
			}
		})
	}
}
