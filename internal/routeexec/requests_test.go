package routeexec

import "testing"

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
		if r.Evidence != "executed-request-call" {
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
