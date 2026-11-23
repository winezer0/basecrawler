package routeexec

import (
	"errors"
	"strings"
	"testing"
)

func TestObservedDocumentTreeAndMutations(t *testing.T) {
	html := []byte(`<!doctype html><html lang="en"><head><base href="/mount/"><title>Actual title</title></head><body><main id="app"><!--boundary--><a class="entry active" href="child" data-token="real-token">A &amp; B</a><span>tail</span></main><svg><path id="icon"/></svg><input value="initial" checked><script>fetch('/must-not-execute-html')</script></body></html>`)
	src := `export const routes=[];
function check(condition,message){if(!condition)throw Error(message);}
check(document instanceof Document&&document.nodeType===9&&document.ownerDocument===null,"document");
check(document.documentElement.tagName==="HTML"&&document.documentElement.parentNode===document&&document.doctype.nodeType===10,"implied structure");
check(document.title==="Actual title"&&document.body.ownerDocument===document&&window.document===document&&self.document===document,"identity");
const root=document.getElementById("app"),link=root.querySelector("a.entry");
check(root.firstChild.nodeType===8&&root.firstChild.nextSibling===link&&link.previousSibling===root.firstChild,"comments/siblings");
check(link.parentElement===root&&link.ownerDocument===document&&link.firstChild.nodeType===3&&link.textContent==="A & B","observed text");
check(root.textContent==="A & Btail"&&link.getRootNode()===document&&link.isConnected,"relationships");
check(link.href==="https://example.test/mount/child"&&link.baseURI==="https://example.test/mount/","base URL");
check(document.getElementById("icon").namespaceURI==="http://www.w3.org/2000/svg","SVG namespace");
check(document.querySelector("input").value==="initial"&&document.querySelector("input").checked,"input attributes");
const copy=link.cloneNode(true);check(copy!==link&&copy.firstChild!==link.firstChild&&!copy.isConnected&&copy.textContent===link.textContent,"clone");
root.insertBefore(copy,link);check(root.children.item(0)===copy,"insert");root.replaceChild(copy,link);check(link.parentNode===null&&copy.parentNode===root,"replace/move");
const fragment=document.createDocumentFragment();fragment.appendChild(document.createTextNode("first"));fragment.appendChild(document.createElement("b"));root.appendChild(fragment);check(fragment.childNodes.length===0&&root.lastChild.tagName==="B","fragment");
const text=copy.firstChild;const remainder=text.splitText(1);check(text.data==="A"&&remainder.data===" & B"&&text.nextSibling===remainder,"split text");
copy.textContent="changed";check(copy.childNodes.length===1&&copy.firstChild.ownerDocument===document&&copy.textContent==="changed","text setter");
let cycle=false;try{copy.appendChild(root)}catch(e){cycle=true}check(cycle,"cycle rejected");
copy.setAttribute("data-observed","actual");check(copy.getAttribute("DATA-observed")==="actual","attribute normalization");copy.removeAttribute("data-observed");check(!copy.hasAttribute("data-observed"),"attribute removal");
check(root.querySelector(".absent")===null&&document.querySelectorAll("a").length===1,"absent matches");
fetch(new URL(copy.getAttribute("href"),document.baseURI));`
	got, err := ExtractByExec([]byte(src), ExecOptions{DocumentURL: "https://example.test/page", DocumentHTML: html})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/mount/child" {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestDocumentSelectorSubsetUsesRealNodes(t *testing.T) {
	src := `export const routes=[];
const root=document.getElementById("scope"),actual=root.querySelector('a[data-value="a b"]');
const selectors=['#scope > a.active','main a.active','[data-value~="b"]','a[href^="/real"]','a[href$="end"]','a[href*="real"]','a:not(.missing)',':scope > a:first-child'];
for(const selector of selectors)if(root.querySelector(selector)!==actual)throw Error("match: "+selector);
if(root.querySelectorAll('a, .active, [href]').length!==1)throw Error("duplicate group match");
if(actual.closest('main')!==root||!actual.matches('.active'))throw Error("matches/closest");
for(const selector of ['a + span','a:hover','a[','a >','[x="unterminated]','',',a']){let failed=false;try{root.querySelector(selector)}catch(e){failed=e instanceof SyntaxError}if(!failed)throw Error("unsupported selector accepted: "+selector);}
if(root.querySelector('[href="/example-only"]')!==null)throw Error("code text became a node");`
	gaps := []string{}
	_, err := ExtractByExec([]byte(src), ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<main id="scope"><a class="active" data-value="a b" href="/real-end">go</a><span></span><pre>&lt;a href="/example-only"&gt;</pre></main>`), OnEnvironmentGap: func(operation, stack string) { gaps = append(gaps, operation) }})
	if err != nil || len(gaps) != 7 {
		t.Fatalf("gaps=%v err=%v", gaps, err)
	}
}

func TestDocumentSnapshotLimitsAreExplicit(t *testing.T) {
	for _, test := range []struct {
		name string
		body []byte
	}{
		{"bytes", make([]byte, maxDocumentBytes+1)},
		{"nodes", []byte(strings.Repeat("<i></i>", maxDocumentNodes))},
		{"depth", []byte(strings.Repeat("<div>", 260))},
	} {
		t.Run(test.name, func(t *testing.T) {
			limits := []string{}
			_, err := ExtractByExec([]byte(`export const routes=[];`), ExecOptions{DocumentHTML: test.body, OnLimit: func(reason string) { limits = append(limits, reason) }})
			if !errors.Is(err, ErrDocumentLimit) || len(limits) != 1 || limits[0] != "document_snapshot_limit" {
				t.Fatalf("limits=%v err=%v", limits, err)
			}
		})
	}
}

func TestRuntimeDiagnosticsExposeCaughtHydrationFailureAndPendingTasks(t *testing.T) {
	src := []byte(`globalThis.TURBOPACK=[["main",1,c=>{Promise.resolve().then(()=>{try{throw Error("caught-hydration-failure")}catch(error){reportError(error)};setTimeout(()=>fetch("/later"),0);});}]];TURBOPACK.push({otherChunks:[],runtimeModuleIds:[1]});`)
	messages := []string{}
	state := map[string]int64{}
	got, err := ExtractByExec(src, ExecOptions{OnRuntimeDiagnostic: func(kind, message string) { messages = append(messages, kind+":"+message) }, OnRuntimeState: func(value map[string]int64) { state = value }})
	if !errors.Is(err, ErrReportedRuntime) || len(got.Requests) != 0 || len(messages) != 3 || !strings.Contains(messages[0], "caught-hydration-failure") || !strings.HasPrefix(messages[1], "runtime_failures:") || !strings.Contains(messages[2], `"origin":"Error\n\tat`) || state["pending_timers"] != 1 {
		t.Fatalf("messages=%v state=%v result=%+v err=%v", messages, state, got, err)
	}
}
