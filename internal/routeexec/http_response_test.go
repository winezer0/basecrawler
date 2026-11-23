package routeexec

import (
	"errors"
	"strings"
	"testing"
)

func TestDownloadedHTTPResponseContinuation(t *testing.T) {
	for _, mode := range []string{"json", "text", "arrayBuffer", "stream"} {
		t.Run(mode, func(t *testing.T) {
			read := `await response.json()`
			switch mode {
			case "text":
				read = `JSON.parse(await response.text())`
			case "arrayBuffer":
				read = `JSON.parse(new TextDecoder().decode(await response.arrayBuffer()))`
			case "stream":
				read = `JSON.parse(new TextDecoder().decode((await response.body.getReader().read()).value))`
			}
			js := `export const routes=[];(async()=>{const response=await fetch('/input',{headers:{'x-mode':'actual'}});if(response.status!==404||response.ok||response.headers.get('content-type')!=='application/json')throw Error('metadata');const data=` + read + `;fetch('/computed/'+data.token);})();`
			opts := ExecOptions{DocumentURL: "https://example.test/docs", DocumentHTML: []byte(`<div></div>`), HTTPResponses: map[string]HTTPResponse{ResponseKey("GET", "https://example.test/input", map[string]string{"x-mode": "actual"}): {URL: "https://example.test/input", Status: 404, Headers: map[string]string{"Content-Type": "application/json"}, Body: []byte(`{"token":"actual-value"}`)}}}
			got, err := ExtractByExec([]byte(js), opts)
			if err != nil || len(got.Requests) != 2 || got.Requests[1].Raw != "https://example.test/computed/actual-value" {
				t.Fatalf("requests=%+v err=%v", got.Requests, err)
			}
		})
	}
}

func TestDownloadedHTTPResponseBoundaries(t *testing.T) {
	for _, scenario := range []string{"missing", "truncated", "different-header", "cancelled", "invalid-json", "consumed"} {
		t.Run(scenario, func(t *testing.T) {
			response := HTTPResponse{URL: "https://example.test/input", Status: 200, Body: []byte(`{"token":"actual"}`)}
			key := ResponseKey("GET", response.URL, nil)
			opts := ExecOptions{DocumentURL: "https://example.test/docs", DocumentHTML: []byte(`<div></div>`), HTTPResponses: map[string]HTTPResponse{key: response}}
			js := `export const routes=[];fetch('/input').then(r=>r.json()).then(data=>fetch('/computed/'+data.token));`
			switch scenario {
			case "missing":
				opts.HTTPResponses = nil
			case "truncated":
				response.Truncated = true
				opts.HTTPResponses[key] = response
			case "different-header":
				js = strings.Replace(js, "fetch('/input')", "fetch('/input',{headers:{rsc:'1'}})", 1)
			case "cancelled":
				js = `export const routes=[];const c=new AbortController();fetch('/input',{signal:c.signal}).then(r=>r.json()).then(data=>fetch('/incorrect')).catch(()=>{});c.abort();`
			case "invalid-json":
				response.Body = []byte("not json")
				opts.HTTPResponses[key] = response
			case "consumed":
				js = `export const routes=[];fetch('/input').then(async r=>{await r.text();await r.text();fetch('/incorrect');});`
			}
			got, err := ExtractByExec([]byte(js), opts)
			for _, r := range got.Requests {
				if strings.Contains(r.Raw, "computed") || strings.Contains(r.Raw, "incorrect") {
					t.Fatalf("unexpected continuation %+v", got.Requests)
				}
			}
			if scenario == "missing" || scenario == "truncated" || scenario == "different-header" {
				if !errors.Is(err, ErrDependencyPending) {
					t.Fatalf("expected pending: %v", err)
				}
			} else if scenario != "cancelled" && err == nil {
				t.Fatal("expected body failure")
			}
		})
	}
}
