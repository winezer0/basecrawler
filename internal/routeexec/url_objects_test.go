package routeexec

import (
	"errors"
	"testing"
	"time"
)

func TestTurbopackRegistrationDoesNotPretendToExecuteModules(t *testing.T) {
	src := []byte(`(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push(["chunk.js",123,function(context){fetch("/not-executed");}]);`)
	got, err := ExtractByExec(src, ExecOptions{})
	if !errors.Is(err, ErrSkipExec) || len(got.Requests) != 0 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestExecutedURLObjectsBuildOnlyReachedRequests(t *testing.T) {
	src := []byte(`export const routes=[];
const target=new URL("../guide?keep=1&keep=2#section",location.href);
const params=target.searchParams;
params.set("_rsc",["computed","token"].join("-"));
params.append("q","a b+~*");target.hash="";
fetch(target,{headers:new Headers([["Rsc","1"],["Next-Url",location.pathname]])});
target.search="other=3";
if(params.get("other")!=="3" || params.has("keep"))throw Error("stale searchParams");
params.append("next","real");
fetch(new Request(target));
function notInvoked(){fetch(new URL("/unreached",location.href));}
`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/docs/start"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 2 {
		t.Fatalf("requests=%+v", got.Requests)
	}
	if got.Requests[0].Raw != "https://example.test/guide?keep=1&keep=2&_rsc=computed-token&q=a+b%2B%7E*" || got.Requests[0].Kind != "rsc" {
		t.Fatalf("computed=%+v", got.Requests[0])
	}
	if got.Requests[1].Raw != "https://example.test/guide?other=3&next=real" {
		t.Fatalf("updated=%+v", got.Requests[1])
	}
}

func TestURLConstructorAcceptsLocationLikeBaseObject(t *testing.T) {
	src := []byte(`export const routes=[];const target=new URL(".",location);if(target.href!=="http://localhost/")throw Error("URL-like base mismatch");fetch(target.href);`)
	got, err := ExtractByExec(src, ExecOptions{Timeout: 3 * time.Second})
	if err != nil {
		t.Fatalf("URL with Location-like base failed: %v", err)
	}
	if len(got.Requests) != 1 || got.Requests[0].Raw != "http://localhost/" {
		t.Fatalf("requests = %+v, want resolved localhost root", got.Requests)
	}
}

func TestURLSubsetRejectsUnsupportedTargets(t *testing.T) {
	src := []byte(`export const routes=[];
for(const value of ["/relative-without-base","javascript:alert(1)","https://user:secret@example.test/"]){
try {fetch(new URL(value));}catch(e){}
}
const params=new URLSearchParams([["b","2"],["a","one"],["a","two"]]);
params.sort();params.delete("a","one");
if(params.getAll("a").join(",")!=="two" || [...params.keys()].join(",")!=="a,b")throw Error("query mismatch");
fetch("/valid?"+params);`)
	got, err := ExtractByExec(src, ExecOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 || got.Requests[0].Raw != "/valid?a=two&b=2" {
		t.Fatalf("requests=%+v", got.Requests)
	}
}
