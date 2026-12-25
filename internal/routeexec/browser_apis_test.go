package routeexec

import (
	"testing"
)

func TestBrowserRandomBoundsAndViews(t *testing.T) {
	code := `export const routes=[];var a=new Uint8Array(40);a.fill(17);var sub=a.subarray(8,24);if(crypto.getRandomValues(sub)!==sub)throw Error("identity");if(a[0]!==17||a[39]!==17)throw Error("offset");for(const C of [Int8Array,Uint8Array,Uint8ClampedArray,Int16Array,Uint16Array,Int32Array,Uint32Array])crypto.getRandomValues(new C(8));var bad=false;try{crypto.getRandomValues(new Float32Array(4))}catch(e){bad=true}if(!bad)throw Error("float accepted");bad=false;try{crypto.getRandomValues(new Uint8Array(65537))}catch(e){bad=e.name==="QuotaExceededError"}if(!bad)throw Error("quota");crypto.getRandomValues(new Uint8Array(0));fetch("/random-ready");`
	got, err := ExtractByExec([]byte(code), ExecOptions{})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("%+v %v", got.Requests, err)
	}
}
func TestNamespacedSVGAttributes(t *testing.T) {
	code := `export const routes=[];var el=document.createElementNS("http://www.w3.org/2000/svg","use");document.body.appendChild(el);var ns="http://www.w3.org/1999/xlink";el.setAttributeNS(ns,"xlink:href","#first");if(el.getAttributeNS(ns,"href")!=="#first"||el.getAttribute("xlink:href")!=="#first"||!el.hasAttribute("xlink:href"))throw Error("read");el.setAttributeNS(ns,"other:href","#second");if(el.getAttributeNS(ns,"href")!=="#second"||el.hasAttribute("xlink:href"))throw Error("replace");el.setAttributeNS("urn:other","o:href","#third");el.removeAttribute("other:href");if(el.hasAttributeNS(ns,"href")||el.getAttributeNS("urn:other","href")!=="#third")throw Error("remove");el.setAttributeNS(null,"viewBox","0 0 10 10");if(el.getAttributeNS(null,"viewBox")!=="0 0 10 10")throw Error("case");var bad=false;try{el.setAttributeNS(null,"x:bad","v")}catch(e){bad=e.name==="NamespaceError"}if(!bad)throw Error("namespace");el.addEventListener("click",()=>fetch("/svg-ready"));el.dispatchEvent(new Event("click"));`
	got, err := ExtractByExec([]byte(code), ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body></body>`)})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("%+v %v", got.Requests, err)
	}
}
