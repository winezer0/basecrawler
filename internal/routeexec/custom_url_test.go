package routeexec

import "testing"

func TestCustomHierarchicalURLInitialization(t *testing.T) {
	for _, source := range []string{
		`const u=new URL("internal://");if(u.href!=="internal://"||u.origin!=="null"||u.host!==""||u.pathname!=="")throw Error("empty authority");`,
		`const u=new URL("app+settings://Host/path?q=one#tab");if(u.href!=="app+settings://Host/path?q=one#tab"||u.origin!=="null"||u.hostname!=="Host")throw Error("custom host");u.searchParams.set("q","two");if(u.href!=="app+settings://Host/path?q=two#tab")throw Error("query update");`,
		`const u=new URL("/path","internal://");if(u.href!=="internal:///path")throw Error("relative path");`,
	} {
		got, err := ExtractByExec([]byte(`export const routes=[];`+source+`fetch("/after-initialization");`), ExecOptions{})
		if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/after-initialization" {
			t.Fatalf("result=%+v err=%v", got, err)
		}
	}
}

func TestCustomURLDoesNotBecomeHTTPRequest(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];fetch(new URL("internal://records/path"));fetch("/real");`), ExecOptions{})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/real" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}
