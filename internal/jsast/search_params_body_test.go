package jsast

import (
	"reflect"
	"testing"
)

func TestSearchParamsFieldsPreserveStaticRequestContract(t *testing.T) {
	requests, ok := Auto(`async function run(){
await fetch('/save',{method:'POST',body:JSON.stringify({query:'blue'})});
await fetch('/form',{method:'POST',headers:{'Content-Type':'application/x-www-form-urlencoded','X-Trace':'declared'},body:new URLSearchParams({term:'green',limit:'3'}).toString()});
}run();`)
	if !ok {
		t.Fatal("static parser failed")
	}
	found := false
	for _, request := range requests {
		if request.Raw != "/form" || request.Evidence != "request-call" {
			continue
		}
		found = true
		if request.Method != "POST" || !reflect.DeepEqual(request.Params, []string{"term", "limit"}) ||
			len(request.JSONBodyParams) != 0 || request.RequestBody != nil || len(request.ParamValues) != 0 ||
			request.Headers["Content-Type"] != "application/x-www-form-urlencoded" || request.Headers["X-Trace"] != "declared" {
			t.Fatalf("static request contract corrupted: %+v", request)
		}
	}
	if !found {
		t.Fatal("missing form request after preceding awaited POST")
	}
}

func TestSearchParamsMutationsRemainStaticFieldEvidence(t *testing.T) {
	rows, ok := Auto(`const form=new URLSearchParams();form.set('name','Ada');form.append('category','books');fetch('/form',{method:'POST',body:form});`)
	if !ok {
		t.Fatal("parser failed")
	}
	found := false
	for _, r := range rows {
		if r.Raw != "/form" || r.Evidence != "request-call" {
			continue
		}
		found = true
		if r.Method != "POST" || !reflect.DeepEqual(r.Params, []string{"name", "category"}) || len(r.JSONBodyParams) != 0 || r.RequestBody != nil || len(r.ParamValues) != 0 {
			t.Fatalf("request=%+v", r)
		}
	}
	if !found {
		t.Fatal("missing request")
	}
}

func TestRequestVariablePreservesStaticContract(t *testing.T) {
	rows, ok := Auto(`const request=new Request('/update?revision=2',{method:'PATCH',headers:{'X-Mode':'preview'},body:JSON.stringify({enabled:true,label:'current'})});fetch(request);`)
	if !ok {
		t.Fatal("parser failed")
	}
	found := false
	for _, r := range rows {
		if r.Raw == "/update?revision=2" && r.Evidence == "request-call" && r.Method == "PATCH" {
			found = true
			if len(r.JSONBodyParams) != 2 || r.Headers["X-Mode"] != "preview" || r.RequestBody != nil || len(r.ParamValues) != 0 {
				t.Fatalf("invalid static contract %+v", r)
			}
		}
	}
	if !found {
		t.Fatal("missing Request contract")
	}
}

func TestURLVariablePreservesStaticQueryContract(t *testing.T) {
	rows, ok := Auto(`const target=new URL('https://example.test/api/detail');target.searchParams.set('itemId','item-01');fetch(target);`)
	if !ok {
		t.Fatal("parser failed")
	}
	found := false
	for _, r := range rows {
		if r.Raw == "https://example.test/api/detail?itemId=item-01" && r.Method == "GET" && r.Evidence == "request-call" {
			found = true
			if !reflect.DeepEqual(r.Params, []string{"itemId"}) || len(r.JSONBodyParams) != 0 || r.RequestBody != nil || len(r.ParamValues) != 0 {
				t.Fatalf("wrong contract %+v", r)
			}
		}
	}
	if !found {
		t.Fatal("missing URL object request")
	}
}
