package routeexec

import "testing"

func TestObservedDynamicImportUsesDeclaringModuleURL(t *testing.T) {
	got, err := ExtractByExec([]byte(`import './nested/parent.js';`), ExecOptions{SourceURL: "https://example.test/entry.js", Modules: map[string][]byte{
		"https://example.test/nested/parent.js": []byte(`import('./child.js').then(m=>fetch(m.endpoint));`),
		"https://example.test/nested/child.js":  []byte(`export const endpoint='/from-child?actual=1';`),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 || got.Requests[0].Raw != "/from-child?actual=1" {
		t.Fatalf("requests=%+v", got.Requests)
	}
}

func TestObservedDynamicImportPreservesRealFailure(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];import('./broken.js').catch(e=>{if(e.message==='real failure')fetch('/caught');});`), ExecOptions{SourceURL: "https://example.test/entry.js", Modules: map[string][]byte{
		"https://example.test/broken.js": []byte(`throw Error('real failure');export const routes=[];`),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 || got.Requests[0].Raw != "/caught" {
		t.Fatalf("requests=%+v", got.Requests)
	}
}
