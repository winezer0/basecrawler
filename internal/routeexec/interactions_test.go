package routeexec

import "testing"

func TestObservedButtonsReplayActualDelegatedHandlers(t *testing.T) {
	src := []byte(`export const routes=[];
 const root=document.querySelector("main");
 root.addEventListener("click",event=>{
  if(event.target.tagName==="BUTTON")
   fetch("/api/"+event.target.getAttribute("data-kind"),{headers:{"X-Clicked":event.target.textContent}});
 });
 `)
	for _, enabled := range []bool{false, true} {
		got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/page", DocumentHTML: []byte(`<main><button data-kind="first">One</button><button data-kind="blocked" disabled>Disabled</button><button data-kind="second">Two</button></main>`), ExploreInteractions: enabled})
		if err != nil {
			t.Fatal(err)
		}
		want := 0
		if enabled {
			want = 2
		}
		if len(got.Requests) != want {
			t.Fatalf("enabled=%v requests=%+v", enabled, got.Requests)
		}
		if enabled && (got.Requests[0].Raw != "https://example.test/api/first" || got.Requests[0].Headers["X-Clicked"] != "One" || got.Requests[1].Raw != "https://example.test/api/second") {
			t.Fatalf("delegated target/context lost: %+v", got.Requests)
		}
	}
}

func TestDOMEventsRespectCaptureBubbleAndPropagation(t *testing.T) {
	src := []byte(`export const routes=[];
 const root=document.querySelector("main"),button=document.querySelector("button"),order=[];
 function check(value,message){if(!value)throw Error(message)}
 root.addEventListener("click",e=>{check(e.target===button&&e.currentTarget===root&&e.eventPhase===1,"capture context");order.push("capture")},true);
 button.addEventListener("click",e=>{check(e.eventPhase===2,"target phase");order.push("target")});
 button.onclick=e=>{check(e.composedPath().includes(root),"event path");order.push("property");return false};
 root.addEventListener("click",e=>{check(e.currentTarget===root&&e.eventPhase===3,"bubble context");order.push("bubble")});
 const event=new Event("click",{bubbles:true,cancelable:true});
 check(button.dispatchEvent(event)===false,"cancelled");check(order.join(",")==="capture,target,property,bubble","order: "+order);
 check(event.target===button&&event.currentTarget===null&&event.eventPhase===0,"post dispatch");
 const other=new Event("stop",{bubbles:true});
 button.addEventListener("stop",e=>{order.push("stop");e.stopImmediatePropagation()});
 button.addEventListener("stop",()=>{throw Error("second target listener ran")});
 root.addEventListener("stop",()=>{throw Error("propagation not stopped")});
 button.dispatchEvent(other);
 fetch("/event-order-verified");
 `)
	got, err := ExtractByExec(src, ExecOptions{DocumentHTML: []byte("<main><button>Run</button></main>")})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/event-order-verified" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestInteractionReplayRunsOnceAndDrainsItsAsyncJobs(t *testing.T) {
	src := []byte(`export const routes=[];
 let count=0;
 const button=document.querySelector("button");
 button.onclick=()=>{if(++count!==1)throw Error("button replayed");Promise.resolve().then(()=>setTimeout(()=>fetch("/after-click-timer"),0))};
 `)
	got, err := ExtractByExec(src, ExecOptions{DocumentHTML: []byte("<button>Run</button>"), ExploreInteractions: true})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/after-click-timer" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestInteractionQueueRefreshesForObservedMutations(t *testing.T) {
	src := []byte(`export const routes=[];
 const root=document.querySelector("main");
 const original=document.querySelector("#original"),disabled=document.querySelector("#disabled");
 disabled.onclick=()=>fetch("/enabled-after-click");
 original.onclick=()=>{
  disabled.disabled=false;
  const added=document.createElement("button");
  added.onclick=()=>fetch("/created-after-click");root.appendChild(added);
 };
 `)
	got, err := ExtractByExec(src, ExecOptions{DocumentHTML: []byte("<main><button id='disabled' disabled>Disabled</button><button id='original'>Run</button><button hidden>Hidden</button></main>"), ExploreInteractions: true})
	if err != nil || len(got.Requests) != 2 || got.Requests[0].Raw != "/enabled-after-click" || got.Requests[1].Raw != "/created-after-click" {
		t.Fatalf("%+v %v", got, err)
	}
}
