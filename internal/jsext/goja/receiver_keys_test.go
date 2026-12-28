package goja

import "testing"

func TestUnknownGetterKeysDoNotProveRequests(t *testing.T) {
	requests, err := Extract([]byte(`res.headers.get("content-type"); depsMap.get("length"); new FormData(form).get("query"); transport.get("/api/observed"); client.get("/users"); fetch("/short");`))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, r := range requests {
		found[r.URL] = true
	}
	for _, key := range []string{"content-type", "length", "query"} {
		if found[key] {
			t.Errorf("getter key emitted: %s", key)
		}
	}
	for _, path := range []string{"/api/observed", "/users", "/short"} {
		if !found[path] {
			t.Errorf("request lost: %s (%+v)", path, requests)
		}
	}
}

func TestSourceMapDirectiveRequiresCommentLine(t *testing.T) {
	requests, err := Extract([]byte(`const text = "//# sourceMappingURL=embedded.js.map ";
//# sourceMappingURL=actual.js.map
`))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, r := range requests {
		if r.Evidence == "comment-reference" {
			found[r.URL] = true
		}
	}
	if found["embedded.js.map"] || !found["actual.js.map"] {
		t.Fatalf("incorrect comment evidence: %+v", requests)
	}
}

func TestSourceMapCommentForms(t *testing.T) {
	for _, source := range []string{"const a=1; //# sourceMappingURL=app.js.map", "/*# sourceMappingURL=app.js.map */", "const text=`\n//# sourceMappingURL=fake.js.map\n`;\n//# sourceMappingURL=app.js.map"} {
		requests, err := Extract([]byte(source))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, request := range requests {
			if request.Evidence == "comment-reference" {
				if request.URL != "app.js.map" {
					t.Errorf("false comment: %+v", request)
				}
				found = true
			}
		}
		if !found {
			t.Errorf("lost map in %q", source)
		}
	}
}

func TestClientModuleArbitraryExportsRemainClues(t *testing.T) {
	requests, err := Extract([]byte(`const module = require("/runtime/client"); module.createContext("/virtual/source"); module.get("/api/users");`))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, request := range requests {
		found[request.URL] = request.Evidence
	}
	if found["/virtual/source"] != "call-candidate" || found["/api/users"] != "request-call" {
		t.Fatalf("incorrect network evidence: %+v", requests)
	}
}
