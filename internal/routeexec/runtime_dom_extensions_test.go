package routeexec

import "testing"

func TestObservedRuntimeDOMAndWindowEvents(t *testing.T) {
	src := []byte(`export const routes=[];let seen=0;function listener(event){if(event.target!==window||event.detail.value!==7)throw Error("window event context");seen++;event.preventDefault();}window.addEventListener("custom",listener,{once:true});if(window.dispatchEvent(new CustomEvent("custom",{detail:{value:7},cancelable:true})))throw Error("cancellation");window.dispatchEvent(new CustomEvent("custom",{detail:{value:7}}));if(seen!==1)throw Error("once");
if(localStorage.getItem("absent")!==null)throw Error("storage absence");localStorage.setItem("key",42);if(localStorage.getItem("key")!=="42"||sessionStorage.getItem("key")!==null)throw Error("storage isolation");localStorage.removeItem("key");if(localStorage.length!==0)throw Error("remove");
const host=document.createElement("route-announcer"),root=host.attachShadow({mode:"open"});root.innerHTML='<span name="inside">shadow</span>';document.body.prepend(host,"first");if(host.shadowRoot!==root||document.body.firstChild!==host||!root.firstChild.isConnected||root.firstChild.getRootNode()!==root||root.firstChild.getRootNode({composed:true})!==document)throw Error("shadow connectivity");if(document.getElementsByName("inside").length!==0||!root.querySelector("span"))throw Error("shadow isolation");let cycle=false;try{root.appendChild(host)}catch(e){cycle=true}if(!cycle)throw Error("shadow cycle accepted");if(!host.toggleAttribute("data-active")||host.toggleAttribute("data-active",undefined)||host.hasAttribute("data-active"))throw Error("toggle");fetch("/dom-verified");`)
	got, err := ExtractByExec(src, ExecOptions{DocumentHTML: []byte(`<body></body>`)})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}
