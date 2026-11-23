package routeexec

import "testing"

func TestExecutionRequestObjectsPreserveRSCContext(t *testing.T) {
	src := []byte(`export const routes=[];
const headers=new Headers([["RSC","1"],["Next-Url","/origin"]]);
headers.set("Next-Router-State-Tree",JSON.stringify(["",{children:["docs",{}]}]));
const request=new Request("/docs?_rsc="+["observed","token"].join("-"),{headers});
const copy=request.clone();headers.set("Next-Url","/mutated");
fetch(copy);
fetch(copy,{method:"POST",headers:new Headers([["X-Mode","override"]])});
fetch("/pair-headers",{headers:[["RSC","1"]]});
function unreachable(){fetch(new Request("/not-reached"));}
`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/origin"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 3 {
		t.Fatalf("requests=%+v", got.Requests)
	}
	r := got.Requests[0]
	if r.Raw != "https://example.test/docs?_rsc=observed-token" || r.Kind != "rsc" || r.Headers["next-url"] != "/origin" || r.Headers["next-router-state-tree"] == "" {
		t.Fatalf("lost request context: %+v", r)
	}
	r = got.Requests[1]
	if r.Method != "POST" || r.Kind == "rsc" || len(r.Headers) != 1 || r.Headers["x-mode"] != "override" {
		t.Fatalf("bad override: %+v", r)
	}
	if got.Requests[2].Kind != "rsc" {
		t.Fatalf("header pairs lost: %+v", got.Requests[2])
	}
}

func TestExecutionHeadersRejectInjection(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];
try {fetch(new Request("/invalid",{headers:[["Rsc","1\r\nInjected: yes"]]}));} catch(e) {}
fetch("/valid");`), ExecOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 || got.Requests[0].Raw != "/valid" {
		t.Fatalf("requests=%+v", got.Requests)
	}
}

func TestExecutionCapturesReachedRequests(t *testing.T) {
	src := []byte(`export const routes=[];
const suffix=["real","route"].join("-");
fetch("/"+suffix+"?_rsc=observed",{headers:{Rsc:"1","Next-Url":"/origin","Next-Router-State-Tree":"actual-state"}});
const xhr=new XMLHttpRequest();xhr.open("POST","/api/"+suffix);xhr.setRequestHeader("Content-Type","application/json");xhr.send();
history.pushState({},"","/navigation/"+suffix);
function notInvoked(){fetch("/unreachable");}
`)
	got, err := ExtractByExec(src, ExecOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 3 {
		t.Fatalf("requests=%+v", got.Requests)
	}
	for _, r := range got.Requests {
		if r.Evidence != "executed-request-call" && !(r.Kind == "navigation" && r.Evidence == "executed-navigation-call") {
			t.Errorf("missing execution evidence: %+v", r)
		}
		if r.Raw == "/real-route?_rsc=observed" && (r.Kind != "rsc" || r.Headers["Next-Router-State-Tree"] != "actual-state") {
			t.Errorf("lost RSC context: %+v", r)
		}
	}
}

func TestExecutionRequestsUseObservedDocumentContext(t *testing.T) {
	src := []byte(`export const routes=[];fetch("relative.json");fetch(location.pathname+"/data");`)
	got, err := ExtractByExec(src, ExecOptions{SourceURL: "https://example.test/assets/app.mjs", DocumentURL: "https://example.test/docs/guide", DocumentBase: "https://example.test/docs/"})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, request := range got.Requests {
		seen[request.Raw] = true
	}
	if !seen["https://example.test/docs/relative.json"] || !seen["https://example.test/docs/guide/data"] {
		t.Fatalf("wrong document context: %+v", got.Requests)
	}
}

func TestExecutionNextRouterBindsOnlySuppliedParameters(t *testing.T) {
	src := []byte(`import {useRouter} from "next/navigation";
const router=useRouter();const slug=["real","slug"].join("-");
router.push({pathname:"/blog/[slug]",query:{slug:slug}});
router.prefetch({pathname:"/blog/[slug]",query:{other:"wrong"}});
router.replace("/plain-route");`)
	got, err := ExtractByExec(src, ExecOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 2 || got.Requests[0].Raw != "/blog/real-slug" || got.Requests[1].Raw != "/plain-route" {
		t.Fatalf("navigation=%+v", got.Requests)
	}
}
