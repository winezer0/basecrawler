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
