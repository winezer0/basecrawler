package goja

import "testing"

func TestLocalRequestInputContracts(t *testing.T) {
	tests := []struct {
		name, src string
		want      bool
	}{
		{"local", `const request=new Request('/update?revision=2',{method:'PATCH',headers:{'Content-Type':'application/json','X-Mode':'preview'},body:JSON.stringify({enabled:true,label:'current'})});fetch(request);`, true},
		{"inline", `fetch(new Request('/update?revision=2',{method:'PATCH',headers:{'Content-Type':'application/json','X-Mode':'preview'},body:JSON.stringify({enabled:true,label:'current'})}));`, true},
		{"reassigned", `let request=new Request('/update',{method:'PATCH'});request=unknown;fetch(request);`, false},
		{"escape", `const request=new Request('/update',{method:'PATCH'});consume(request);fetch(request);`, false},
		{"alias", `const request=new Request('/update',{method:'PATCH'});const alias=request;fetch(alias);`, false},
		{"headers mutated", `const request=new Request('/update',{method:'PATCH'});request.headers.set('X-Mode','other');fetch(request);`, false},
		{"shadow", `function run(Request){const request=new Request('/update',{method:'PATCH'});fetch(request);}`, false},
		{"shadow fetch", `function run(fetch){const request=new Request('/update',{method:'PATCH'});fetch(request);}`, false},
		{"dynamic URL", `const request=new Request(target,{method:'PATCH'});fetch(request);`, false},
		{"spread", `const request=new Request('/update',{method:'PATCH',...unknown});fetch(request);`, false},
		{"getter", `const request=new Request('/update',{get method(){return 'PATCH'}});fetch(request);`, false},
		{"override remains unknown", `const request=new Request('/update',{method:'PATCH'});fetch(request,unknown);`, false},
		{"global override", `globalThis.Request=custom;const request=new Request('/update',{method:'PATCH'});fetch(request);`, false},
		{"global property override", `Object.defineProperty(globalThis,'Request',{value:custom});const request=new Request('/update',{method:'PATCH'});fetch(request);`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, err := Extract([]byte(tt.src))
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, r := range rows {
				if r.Method == "PATCH" && r.Evidence == "request-call" {
					found = true
					if tt.want && (r.URL != "/update?revision=2" || len(r.JSONBodyParams) != 2 || r.Headers["X-Mode"] != "preview") {
						t.Fatalf("lost contract %+v", r)
					}
				}
			}
			if found != tt.want {
				t.Fatalf("found=%v want=%v rows=%+v", found, tt.want, rows)
			}
		})
	}
}
