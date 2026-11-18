package routeexec

import (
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
	got, err := ExtractByExec(src, ExecOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("routes=%d chunks=%d", len(got.Routes), len(got.Chunks))
}
