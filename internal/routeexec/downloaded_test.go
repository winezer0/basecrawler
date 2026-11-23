package routeexec

import (
	"encoding/json"
	"os"
	"testing"
)

func TestDownloadedRuntimeFixture(t *testing.T) {
	path := os.Getenv("ROUTE_EXEC_FIXTURE")
	if path == "" {
		t.Skip("optional downloaded fixture")
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if dst := os.Getenv("ROUTE_EXEC_DEBUG_OUT"); dst != "" {
		if cjs, e := esmToCJS(src); e == nil {
			if e = os.WriteFile(dst, cjs, 0600); e != nil {
				t.Fatal(e)
			}
		}
	}
	opts := ExecOptions{SourceURL: os.Getenv("ROUTE_EXEC_SOURCE_URL"), DocumentURL: os.Getenv("ROUTE_EXEC_DOCUMENT_URL")}
	if manifest := os.Getenv("ROUTE_EXEC_MODULE_MANIFEST"); manifest != "" {
		data, e := os.ReadFile(manifest)
		if e != nil {
			t.Fatal(e)
		}
		var files map[string]string
		if e := json.Unmarshal(data, &files); e != nil {
			t.Fatal(e)
		}
		opts.Modules = map[string][]byte{}
		for url, path := range files {
			body, e := os.ReadFile(path)
			if e != nil {
				t.Fatal(e)
			}
			opts.Modules[url] = body
		}
	}
	got, err := ExtractByExec(src, opts)
	t.Logf("routes=%d chunks=%d requests=%d", len(got.Routes), len(got.Chunks), len(got.Requests))
	if err != nil {
		t.Fatal(err)
	}
}
