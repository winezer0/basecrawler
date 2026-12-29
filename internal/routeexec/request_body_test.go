package routeexec

import "testing"

func TestCapturedTextBodiesPreserveConstructionAndVariants(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];
const request=new Request('/submit',{method:'POST',headers:{'X-Proof':'actual'},body:'{"value":1}'});
fetch(request.clone());fetch(request,{body:'{"value":2}'});
const xhr=new XMLHttpRequest();xhr.open('PATCH','/patch');xhr.send('patch-body');`), ExecOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 3 {
		t.Fatalf("requests=%+v", got.Requests)
	}
	for index, body := range []string{`{"value":1}`, `{"value":2}`, "patch-body"} {
		request := got.Requests[index]
		if request.RequestBody == nil || *request.RequestBody != body || request.Evidence != "executed-request-call" {
			t.Fatalf("request=%+v want body=%s", request, body)
		}
		if index < 2 && request.Headers["x-proof"] != "actual" {
			t.Fatalf("headers=%v", request.Headers)
		}
	}
}

func TestCapturedBodiesRetainEmptyAndReportLimit(t *testing.T) {
	limited := false
	got, err := ExtractByExec([]byte(`export const routes=[];fetch('/empty',{method:'POST',body:''});fetch('/large',{method:'POST',body:'x'.repeat(65537)});`), ExecOptions{
		OnLimit: func(reason string) { limited = limited || reason == "request_capture_limit" },
	})
	if err != nil {
		t.Fatal(err)
	}
	if !limited || len(got.Requests) != 2 || got.Requests[0].RequestBody == nil || *got.Requests[0].RequestBody != "" || got.Requests[1].RequestBody != nil {
		t.Fatalf("requests=%+v limited=%v", got.Requests, limited)
	}
}

func TestSearchParamsRequestBodiesPreserveSnapshotAndEncoding(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];
const form=new URLSearchParams([['name','Ada Lovelace'],['name','a+b'],['category','books & art']]);
const request=new Request('/form',{method:'POST',body:form});
form.set('name','later');
fetch(request.clone());
fetch('/direct',{method:'POST',body:form});
fetch(request,{headers:{'CoNtEnT-TyPe':'custom/type'},body:new URLSearchParams({replacement:'yes'})});
fetch('/empty',{method:'POST',body:new URLSearchParams()});`), ExecOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"name=Ada+Lovelace&name=a%2Bb&category=books+%26+art", "name=later&category=books+%26+art", "replacement=yes", ""}
	if len(got.Requests) != len(want) {
		t.Fatalf("requests=%+v", got.Requests)
	}
	for i, r := range got.Requests {
		if r.RequestBody == nil || *r.RequestBody != want[i] {
			t.Fatalf("request %d=%+v want body=%q", i, r, want[i])
		}
		contentType := ""
		for k, v := range r.Headers {
			if k == "content-type" || k == "CoNtEnT-TyPe" {
				contentType = v
			}
		}
		if i == 2 {
			if contentType != "custom/type" {
				t.Fatalf("explicit header lost: %+v", r)
			}
		} else if contentType != "application/x-www-form-urlencoded;charset=UTF-8" {
			t.Fatalf("missing form type: %+v", r)
		}
	}
}

func TestSearchParamsBodyDoesNotSerializeUnrelatedObjects(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];
const real=new URLSearchParams({actual:'value'});real.toString=()=>{throw Error('custom serializer must not run')};
fetch('/real',{method:'POST',body:real});
fetch('/unknown',{method:'POST',body:{toString(){throw Error('unknown serializer must not run')}}});`), ExecOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 2 || got.Requests[0].RequestBody == nil || *got.Requests[0].RequestBody != "actual=value" || got.Requests[1].RequestBody != nil {
		t.Fatalf("requests=%+v", got.Requests)
	}
}
