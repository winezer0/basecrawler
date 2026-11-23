package routeexec

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTaskPumpCheckpointsMicrotasksBeforeNextTimer(t *testing.T) {
	body := `const order=[];
setTimeout(()=>{order.push("first");Promise.resolve().then(()=>{order.push("micro");setTimeout(()=>{order.push("third");if(order.join(",")!=="first,micro,second,third")throw Error("task order "+order);fetch("/verified");fetch("/verified");},0);});},0);
setTimeout(()=>{order.push("second");if(order[1]!=="micro")throw Error("missing checkpoint");},0);`
	for _, mode := range []string{"esm", "webpack", "turbopack"} {
		t.Run(mode, func(t *testing.T) {
			src := "export const routes=[];" + body
			if mode == "webpack" {
				src = `self.webpackChunkapp.push([[1],{1:function(){` + body + `}}]);`
			}
			if mode == "turbopack" {
				src = `globalThis.TURBOPACK=[["main",1,c=>{` + body + `}]];TURBOPACK.push({otherChunks:[],runtimeModuleIds:[1]});`
			}
			state := map[string]int64{}
			got, err := ExtractByExec([]byte(src), ExecOptions{OnRuntimeState: func(value map[string]int64) { state = value }})
			if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/verified" || state["task_callbacks"] != 3 || state["pending_timers"] != 0 {
				t.Fatalf("state=%v requests=%+v err=%v", state, got.Requests, err)
			}
		})
	}
}

func TestTaskPumpIntervalCanceledFromMicrotask(t *testing.T) {
	src := []byte(`export const routes=[];let count=0;const id=setInterval(()=>{count++;Promise.resolve().then(()=>{clearInterval(id);fetch("/once-"+count);});},1);`)
	got, err := ExtractByExec(src, ExecOptions{})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/once-1" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestTaskPumpPreservesRequestsBeforeAsyncFailure(t *testing.T) {
	src := []byte(`export const routes=[];setTimeout(()=>{fetch("/before-error");Promise.resolve().then(()=>{throw Error("late-failure")});},0);`)
	got, err := ExtractByExec(src, ExecOptions{})
	if err == nil || !strings.Contains(err.Error(), "late-failure") || len(got.Requests) != 1 || got.Requests[0].Raw != "/before-error" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestTaskPumpBudgetSpansAllMicrotaskRounds(t *testing.T) {
	state := map[string]int64{}
	limits := []string{}
	src := []byte(`export const routes=[];function loop(){Promise.resolve().then(()=>setTimeout(loop,0))}setTimeout(loop,0);`)
	_, err := ExtractByExec(src, ExecOptions{OnRuntimeState: func(value map[string]int64) { state = value }, OnLimit: func(reason string) { limits = append(limits, reason) }})
	if !errors.Is(err, ErrTaskLimit) || state["task_callbacks"] != 128 || state["pending_timers"] != 1 || len(limits) != 1 || limits[0] != "execution_task_limit" {
		t.Fatalf("state=%v limits=%v err=%v", state, limits, err)
	}
}

func TestTaskPumpTimerCanResolvePendingStreamRead(t *testing.T) {
	src := []byte(`export const routes=[];let controller;const stream=new ReadableStream({start(c){controller=c}});stream.getReader().read().then(result=>fetch("/"+result.value));setTimeout(()=>{controller.enqueue("actual-data");controller.close();},0);`)
	got, err := ExtractByExec(src, ExecOptions{})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/actual-data" {
		t.Fatalf("%+v %v", got, err)
	}
	_, err = ExtractByExec([]byte(`export const routes=[];new ReadableStream({start(){}}).getReader().read();`), ExecOptions{})
	if !errors.Is(err, ErrExecutionPending) {
		t.Fatalf("waiting input incorrectly completed: %v", err)
	}
}

func TestTaskPumpInfiniteMicrotasksHonorDeadline(t *testing.T) {
	_, err := ExtractByExec([]byte(`export const routes=[];setTimeout(()=>{function again(){Promise.resolve().then(again)}again();},0);`), ExecOptions{Timeout: 100 * time.Millisecond})
	if !errors.Is(err, ErrTimeLimit) {
		t.Fatalf("deadline not honored: %v", err)
	}
}

func TestNavigationEvidenceDoesNotHideHTTPCallAtSameURL(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];history.replaceState({},"","/same");fetch("/same");fetch("/same");`), ExecOptions{})
	if err != nil || len(got.Requests) != 2 || got.Requests[0].Kind != "navigation" || got.Requests[0].Evidence != "executed-navigation-call" || got.Requests[1].Kind == "navigation" || got.Requests[1].Evidence != "executed-request-call" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestObservedFragmentParsingAndLiveAttributes(t *testing.T) {
	src := []byte(`export const routes=[];const root=document.getElementById("root");root.innerHTML='<p id="content" data-a="one" data-b="two">A &amp; B</p><iframe></iframe><script>fetch("/not-executed")</script>';
const content=document.getElementById("content");if(content.textContent!=="A & B"||content.ownerDocument!==document||root.querySelector("iframe") instanceof HTMLIFrameElement!==true||document.body instanceof HTMLIFrameElement)throw Error("incorrect fragment tree");
const attrs=content.attributes,first=attrs[0],firstValue=first.value;while(attrs.length)content.removeAttributeNode(attrs[0]);if(content.getAttributeNames().length||first.ownerElement!==null||first.value!==firstValue||attrs.item(999)!==null||attrs[999]!==undefined)throw Error("attribute collection not live");
const table=document.createElement("table");table.innerHTML='<tr><td>actual-cell</td></tr>';if(table.firstChild.localName!=="tbody"||table.querySelector("td").textContent!=="actual-cell")throw Error("fragment context lost");
fetch("/verified-"+table.querySelector("td").textContent);root.innerHTML=null;if(root.childNodes.length)throw Error("null innerHTML did not clear children");`)
	got, err := ExtractByExec(src, ExecOptions{DocumentHTML: []byte(`<main id="root"></main>`)})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/verified-actual-cell" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestTurbopackCompactNamedReExports(t *testing.T) {
	src := []byte(`globalThis.TURBOPACK=[["main",1,c=>{const dep=c.i(3);if(dep.alias!=="original"||dep.second!=="constant")throw Error("initial exports");c.r(2).set();fetch("/"+dep.alias);},2,c=>{let value="original";c.s(["value",()=>value,"other",0,"constant","set",0,()=>{value="updated"}]);},3,c=>{c.S([2,"alias,value,second,other"])}]];TURBOPACK.push({otherChunks:[],runtimeModuleIds:[1]});`)
	got, err := ExtractByExec(src, ExecOptions{})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/updated" {
		t.Fatalf("%+v %v", got, err)
	}
}
