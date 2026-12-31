package routeexec

import "testing"

func TestCustomElementUpgradeAndLifecycle(t *testing.T) {
	src := []byte(`export const routes=[];
const original=document.querySelector('sample-widget');let constructed=0,connected=0,removed=0,attributes=[];
class Widget extends HTMLElement {
 static get observedAttributes(){return ['data-id'];}
 constructor(){super();constructed++;this.attachShadow({mode:'open'}).innerHTML='<button>Run</button>';}
 connectedCallback(){connected++;}
 disconnectedCallback(){removed++;}
 attributeChangedCallback(name,old,value){attributes.push([name,old,value]);}
}
customElements.define('sample-widget',Widget);
if(original!==document.querySelector('sample-widget')||!(original instanceof Widget)||constructed!==1||connected!==1)throw Error('upgrade identity');
if(original.shadowRoot.querySelector('button')===null||document.querySelector('button')!==null)throw Error('shadow isolation');
original.setAttribute('data-id','second');original.remove();document.body.append(original);
if(connected!==2||removed!==1||JSON.stringify(attributes)!==JSON.stringify([['data-id',null,'first'],['data-id','first','second']]))throw Error('lifecycle');
const fresh=document.createElement('sample-widget');if(!(fresh instanceof Widget)||!fresh.shadowRoot||constructed!==2)throw Error('create');
const direct=new Widget();if(direct.localName!=='sample-widget'||!direct.shadowRoot)throw Error('direct constructor');
let duplicate=false;try{customElements.define('other-widget',Widget);}catch(e){duplicate=true;}if(!duplicate)throw Error('duplicate');
let invalid=false;try{customElements.define('invalid',class extends HTMLElement{});}catch(e){invalid=true;}if(!invalid)throw Error('name');
customElements.whenDefined('sample-widget').then(value=>{if(value!==Widget)throw Error('whenDefined');fetch('/verified');});`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><sample-widget data-id="first"></sample-widget></body>`)})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestCustomElementShadowInteractions(t *testing.T) {
	for _, tc := range []struct {
		name, html, style string
		want              bool
	}{
		{"visible", "", "", true},
		{"disabled", "disabled", "", false},
		{"hidden-host", "", "display:none", false},
		{"inert-host", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inert := ""
			if tc.name == "inert-host" {
				inert = " inert"
			}
			src := []byte(`export const routes=[];customElements.define('action-widget',class extends HTMLElement{constructor(){super();const root=this.attachShadow({mode:'open'});root.innerHTML='<button ` + tc.html + `>Run</button>';root.querySelector('button').addEventListener('click',()=>fetch('/clicked'));}});`)
			got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><action-widget style="` + tc.style + `"` + inert + `></action-widget></body>`), ExploreInteractions: true})
			if err != nil || (len(got.Requests) == 1) != tc.want || len(got.Requests) > 1 {
				t.Fatalf("result=%+v err=%v", got, err)
			}
		})
	}
}

func TestCustomElementNativeLinkCancellation(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		src := `export const routes=[];customElements.define('link-widget',class extends HTMLElement{constructor(){super();const root=this.attachShadow({mode:'open'});root.innerHTML='<a href="details">Open</a>';`
		if cancel {
			src += `root.querySelector('a').addEventListener('click',event=>event.preventDefault());`
		}
		src += `}});`
		got, err := ExtractByExec([]byte(src), ExecOptions{DocumentURL: "https://example.test/catalog/", DocumentHTML: []byte(`<body><link-widget></link-widget></body>`), ExploreInteractions: true})
		if err != nil || (len(got.Requests) == 1) == cancel || len(got.Requests) > 1 {
			t.Fatalf("cancel=%v result=%+v err=%v", cancel, got, err)
		}
	}
}

func TestCustomElementDynamicMarkupAndDetachedUpgrade(t *testing.T) {
	src := []byte(`export const routes=[];let observed=[];
class Widget extends HTMLElement {static get observedAttributes(){return ['data-id'];}constructor(){super();if(this.getAttribute('data-id')!=='real')throw Error('lost parsed attributes');this.attachShadow({mode:'open'});}attributeChangedCallback(name,old,value){observed.push(value);}}
customElements.define('parsed-widget',Widget);
const container=document.createElement('div');container.innerHTML='<parsed-widget data-id="real"></parsed-widget>';
const node=container.firstChild;if(!(node instanceof Widget)||!node.shadowRoot||observed[0]!=='real')throw Error('parsed upgrade');
const detached=document.createElement('later-widget');class Later extends HTMLElement{constructor(){super();this.attachShadow({mode:'open'});}}
customElements.define('later-widget',Later);if(detached.shadowRoot)throw Error('detached unexpectedly upgraded');customElements.upgrade(detached);if(!detached.shadowRoot)throw Error('explicit upgrade');fetch('/verified');`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body></body>`)})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestCustomElementShadowStylesHideControls(t *testing.T) {
	src := []byte(`export const routes=[];customElements.define('styled-widget',class extends HTMLElement{constructor(){super();const root=this.attachShadow({mode:'open'});root.innerHTML='<style>button{display:none}</style><button>Run</button>';root.querySelector('button').addEventListener('click',()=>fetch('/must-not-send'));}});`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><styled-widget></styled-widget></body>`), ExploreInteractions: true})
	if err != nil || len(got.Requests) != 0 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestCustomElementFailedAndClosedAreNotClicked(t *testing.T) {
	for _, tc := range []struct{ name, mode, failure string }{
		{"failed-constructor", "open", `throw Error('construction failed');`},
		{"closed-root", "closed", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte(`export const routes=[];customElements.define('blocked-widget',class extends HTMLElement{constructor(){super();` + tc.failure + `const root=this.attachShadow({mode:'` + tc.mode + `'});root.innerHTML='<button>Run</button>';root.querySelector('button').addEventListener('click',()=>fetch('/must-not-send'));}connectedCallback(){` + tc.failure + `}});`)
			got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><blocked-widget></blocked-widget></body>`), ExploreInteractions: true})
			if len(got.Requests) != 0 {
				t.Fatalf("result=%+v err=%v", got, err)
			}
		})
	}
}

func TestCustomElementRepeatedUpgradeDoesNotReplay(t *testing.T) {
	src := []byte(`export const routes=[];let constructors=0,connections=0;
customElements.define('once-widget',class extends HTMLElement{constructor(){super();constructors++;this.attachShadow({mode:'open'}).innerHTML='<button>Run</button>';this.shadowRoot.querySelector('button').addEventListener('click',()=>fetch('/once'));}connectedCallback(){connections++;}});
customElements.upgrade(document);customElements.upgrade(document);customElements.upgrade(document.querySelector('once-widget'));
if(constructors!==1||connections!==1)throw Error('repeated upgrade');`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><once-widget></once-widget></body>`), ExploreInteractions: true})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestCustomElementDynamicConnectionAndRemoval(t *testing.T) {
	src := []byte(`export const routes=[];let constructors=0,connections=0,removals=0;
const before=document.createElement('dynamic-widget');
customElements.define('dynamic-widget',class extends HTMLElement{constructor(){super();constructors++;}connectedCallback(){connections++;}disconnectedCallback(){removals++;}});
document.body.append(before);if(constructors!==1||connections!==1)throw Error('insert upgrade');
const wrapper=document.createElement('div');document.body.append(wrapper);wrapper.append(before);
if(connections!==2||removals!==1)throw Error('move lifecycle');
wrapper.textContent='';if(removals!==2)throw Error('text removal lifecycle');
wrapper.append(before);wrapper.innerHTML='';if(connections!==3||removals!==3)throw Error('markup removal lifecycle');
fetch('/verified');`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body></body>`)})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestCustomElementHostCanCancelNavigation(t *testing.T) {
	src := []byte(`export const routes=[];customElements.define('cancel-widget',class extends HTMLElement{constructor(){super();const root=this.attachShadow({mode:'open'});root.innerHTML='<a href="/must-not-navigate">Open</a>';this.addEventListener('click',event=>event.preventDefault());}});`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><cancel-widget></cancel-widget></body>`), ExploreInteractions: true})
	if err != nil || len(got.Requests) != 0 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestCustomElementFailedConstructionPreservesRealHandlers(t *testing.T) {
	// A browser preserves nodes and listeners created before the exception; only
	// lifecycle initialization must be suppressed for the failed element.
	src := []byte(`export const routes=[];customElements.define('partial-widget',class extends HTMLElement{constructor(){super();const root=this.attachShadow({mode:'open'});root.innerHTML='<button>Run</button>';root.querySelector('button').addEventListener('click',()=>fetch('/actual-button'));throw Error('construction failed');}connectedCallback(){fetch('/must-not-initialize');}});customElements.upgrade(document);`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><partial-widget></partial-widget></body>`), ExploreInteractions: true})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/actual-button" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestCustomElementShadowEventBoundaries(t *testing.T) {
	src := []byte(`export const routes=[];
const host=document.createElement('event-widget'),root=host.attachShadow({mode:'closed'}),button=document.createElement('button');root.append(button);document.body.append(host);
let outside=0,inside=0;
root.addEventListener('check',e=>{inside++;if(e.target!==button||!e.composedPath().includes(button))throw Error('inside event context');});
host.addEventListener('check',e=>{outside++;if(e.target!==host||e.eventPhase!==2||e.composedPath().includes(button)||e.composedPath().includes(root))throw Error('closed root retargeting');});
button.dispatchEvent(new Event('check',{bubbles:true}));if(inside!==1||outside!==0)throw Error('non-composed event escaped');
button.dispatchEvent(new Event('check',{bubbles:true,composed:true}));if(inside!==2||outside!==1)throw Error('composed event missing');fetch('/verified');`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body></body>`)})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/verified" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestCustomElementNavigationUsesPostHandlerHref(t *testing.T) {
	for _, href := range []string{"actual", "#local"} {
		src := []byte(`export const routes=[];customElements.define('changing-widget',class extends HTMLElement{constructor(){super();const root=this.attachShadow({mode:'open'});root.innerHTML='<a href="obsolete">Open</a>';const link=root.querySelector('a');link.addEventListener('click',()=>link.setAttribute('href','` + href + `'));}});`)
		got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/catalog/", DocumentHTML: []byte(`<body><changing-widget></changing-widget></body>`), ExploreInteractions: true})
		want := 0
		if href == "actual" {
			want = 1
		}
		if err != nil || len(got.Requests) != want {
			t.Fatalf("href=%s result=%+v err=%v", href, got, err)
		}
		if want == 1 && got.Requests[0].Raw != "https://example.test/catalog/actual" {
			t.Fatalf("request=%+v", got.Requests[0])
		}
	}
}
