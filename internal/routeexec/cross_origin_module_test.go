package routeexec

import (
	"strconv"
	"strings"
	"testing"
)

func TestObservedCrossOriginModule(t *testing.T) {
	got, err := ExtractByExec([]byte(`import {send} from "https://cdn.example.test/app.js";send();`), ExecOptions{SourceURL: "https://page.example.test/entry.js", Modules: map[string][]byte{"https://cdn.example.test/app.js": []byte(`export function send(){fetch("https://page.example.test/search",{method:"POST",body:JSON.stringify({query:"blue"})});}`)}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 || got.Requests[0].RequestBody == nil || *got.Requests[0].RequestBody != `{"query":"blue"}` {
		t.Fatalf("requests=%+v", got.Requests)
	}
}

func TestUnobservedCrossOriginModuleDoesNotExecute(t *testing.T) {
	dependencies := 0
	got, err := ExtractByExec([]byte(`import "https://cdn.example.test/missing.js";fetch("https://page.example.test/must-not-run");`), ExecOptions{SourceURL: "https://page.example.test/entry.js", OnDependency: func(string) { dependencies++ }})
	if err == nil {
		t.Fatal("missing dependency must interrupt execution")
	}
	if len(got.Requests) != 0 || dependencies != 0 {
		t.Fatalf("requests=%+v dependencies=%d", got.Requests, dependencies)
	}
}

func TestCachedModuleProtocols(t *testing.T) {
	for _, target := range []string{"http://cdn.example.test/app.js", "https://cdn.example.test/app.js", "file:///app.js", "ftp://cdn.example.test/app.js"} {
		t.Run(target, func(t *testing.T) {
			got, err := ExtractByExec([]byte("import "+strconv.Quote(target)+";"), ExecOptions{SourceURL: "https://page.example.test/entry.js", Modules: map[string][]byte{target: []byte(`fetch("https://page.example.test/proof")`)}})
			allowed := strings.HasPrefix(target, "http:") || strings.HasPrefix(target, "https:")
			if allowed {
				if err != nil || len(got.Requests) != 1 {
					t.Fatalf("err=%v requests=%+v", err, got.Requests)
				}
			} else if err == nil || len(got.Requests) != 0 {
				t.Fatalf("non HTTP module executed: err=%v requests=%+v", err, got.Requests)
			}
		})
	}
}
