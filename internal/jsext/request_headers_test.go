package jsext_test

import (
	"reflect"
	"testing"

	"github.com/winezer0/basecrawler/internal/jsast"
	"github.com/winezer0/basecrawler/internal/jsext"
	"github.com/winezer0/basecrawler/internal/jsext/goja"
	"github.com/winezer0/basecrawler/internal/jsext/treesitter"
)

func TestExtractsStaticHeadersFromRequestSinks(t *testing.T) {
	source := []byte(`
fetch("/api/fetch", {headers: {"x-request-context": "fetch"}});
axios.get("/api/axios-get", {headers: {"X-Request-Context": "axios-get"}});
axios.post("/api/axios-post", {item: 1}, {headers: {"X-Request-Context": "axios-post"}});
$.ajax({url: "/api/jquery", headers: {"X-Request-Context": "jquery"}});
fetch("/api/headers-constructor", {headers: new Headers({"X-Request-Context": "headers-constructor"})});
const dynamicHeaders = getHeaders();
fetch("/api/dynamic", {headers: dynamicHeaders});
fetch("/api/dynamic-expression", {headers: {"X-Request-Context": variant + ":" + label}});
const componentHeaders = {"X-Request-Context": variant + ":" + label};
fetch("/api/dynamic-object", {headers: componentHeaders});

function firstXHR() {
  const xhr = new XMLHttpRequest();
  xhr.open("GET", "/api/xhr-first");
  xhr.setRequestHeader("X-Request-Context", "xhr-first");
  xhr.send();
}
function secondXHR() {
  const xhr = new XMLHttpRequest();
  xhr.open("GET", "/api/xhr-second");
  xhr.setRequestHeader("X-Request-Context", "xhr-second");
  xhr.send();
}
`)
	engines := []struct {
		name  string
		parse jsext.Engine
	}{
		{name: "goja", parse: goja.Extract},
		{name: "treesitter", parse: treesitter.Extract},
	}
	want := map[string]map[string]string{
		"/api/fetch":               {"X-Request-Context": "fetch"},
		"/api/axios-get":           {"X-Request-Context": "axios-get"},
		"/api/axios-post":          {"X-Request-Context": "axios-post"},
		"/api/jquery":              {"X-Request-Context": "jquery"},
		"/api/headers-constructor": {"X-Request-Context": "headers-constructor"},
		"/api/xhr-first":           {"X-Request-Context": "xhr-first"},
		"/api/xhr-second":          {"X-Request-Context": "xhr-second"},
	}

	for _, engine := range engines {
		t.Run(engine.name, func(t *testing.T) {
			requests, err := engine.parse(source)
			if err != nil {
				t.Fatal(err)
			}
			found := make(map[string]jsext.Request)
			for _, request := range requests {
				if request.Evidence == jsext.EvidenceCall {
					found[request.URL] = request
				}
			}
			for raw, headers := range want {
				request, ok := found[raw]
				if !ok {
					t.Fatalf("missing request %q in %+v", raw, requests)
				}
				if !reflect.DeepEqual(request.Headers, headers) {
					t.Errorf("headers for %q = %v, want %v", raw, request.Headers, headers)
				}
			}
			if request, ok := found["/api/axios-post"]; !ok || request.Method != "POST" {
				t.Errorf("Axios POST request = %+v", request)
			}
			if request, ok := found["/api/jquery"]; !ok || request.Method != "GET" {
				t.Errorf("jQuery default method request = %+v", request)
			}
			for _, raw := range []string{"/api/dynamic", "/api/dynamic-expression", "/api/dynamic-object"} {
				request, ok := found[raw]
				if !ok {
					t.Errorf("missing dynamic-header request call %q", raw)
					continue
				}
				if len(request.Headers) != 0 {
					t.Errorf("dynamic headers for %q were guessed: %v", raw, request.Headers)
				}
			}
		})
	}
}

func TestStaticHeadersDoNotMergeAcrossSameURLCalls(t *testing.T) {
	requests, parsed := jsast.Auto(`
fetch("/api/shared", {headers: {"X-Request-Context": "first"}});
fetch("/api/shared", {headers: {"X-Request-Context": "second"}});
`)
	if !parsed {
		t.Fatal("source was not parsed")
	}
	values := make(map[string]bool)
	for _, request := range requests {
		if request.Raw == "/api/shared" && request.Evidence == jsext.EvidenceCall {
			values[request.Headers["X-Request-Context"]] = true
		}
	}
	if !values["first"] || !values["second"] || len(values) != 2 {
		t.Fatalf("same-URL request contexts were merged: %+v", requests)
	}
}

func TestStaticHeaderValidation(t *testing.T) {
	headers := jsext.SetStaticHeader(nil, "x-proof", "ok")
	headers = jsext.SetStaticHeader(headers, "Bad Header", "ignored")
	headers = jsext.SetStaticHeader(headers, "X-Invalid", "line1\r\nline2")
	if !reflect.DeepEqual(headers, map[string]string{"X-Proof": "ok"}) {
		t.Fatalf("validated headers = %v", headers)
	}
}
