package routeexec

import "testing"

func TestSubmitControlReplaysFormSubmitHandlerWithoutNativeRequest(t *testing.T) {
	source := []byte(`export const routes=[];
const form=document.querySelector("form");
form.addEventListener("submit",event=>{
  event.preventDefault();
  fetch("/api/search",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({query:"blue"})});
});`)
	got, err := ExtractByExec(source, ExecOptions{
		SourceURL:           "https://example.test/assets/app.js",
		DocumentURL:         "https://example.test/",
		DocumentHTML:        []byte(`<form action="/native-submit" method="post"><input name="query" value="blue"><button type="submit">Search</button></form>`),
		ExploreInteractions: true,
	})
	if err != nil {
		t.Fatalf("ExtractByExec: %v", err)
	}
	var apiCalls, nativeSubmits int
	for _, request := range got.Requests {
		switch request.Raw {
		case "https://example.test/api/search":
			apiCalls++
			if request.Method != "POST" || request.RequestBody == nil || *request.RequestBody != `{"query":"blue"}` {
				t.Errorf("API call contract = %+v", request)
			}
		case "https://example.test/native-submit":
			nativeSubmits++
		}
	}
	if apiCalls != 1 {
		t.Fatalf("captured API calls = %d, requests=%+v", apiCalls, got.Requests)
	}
	if nativeSubmits != 0 {
		t.Fatalf("native form submission should not be captured or sent: %+v", got.Requests)
	}
}
