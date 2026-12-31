package routeexec

import "testing"

func TestAutomaticSlotDistribution(t *testing.T) {
	src := []byte(`export const routes=[];
const host=document.querySelector('sample-widget'),root=host.attachShadow({mode:'open'});
root.innerHTML='<slot><b>Fallback</b></slot><slot name="actions"></slot><slot name="actions"></slot>';
const slots=root.querySelectorAll('slot'),plain=document.querySelector('#plain'),named=document.querySelector('#named'),missing=document.querySelector('#missing');
if(!(slots[0] instanceof HTMLSlotElement)||slots[0].assignedElements()[0]!==plain||slots[1].assignedElements()[0]!==named||slots[2].assignedNodes().length!==0)throw Error('distribution');
if(plain.assignedSlot!==slots[0]||named.assignedSlot!==slots[1]||missing.assignedSlot!==null)throw Error('assignedSlot');
if(host.querySelectorAll('slot').length||root.querySelector('#plain'))throw Error('selector isolation');
if(plain.parentNode!==host||plain.getRootNode()!==document)throw Error('ownership changed');
named.slot='';if(named.assignedSlot!==slots[0]||slots[1].assignedNodes().length)throw Error('reassignment');
const fallback=document.createElement('slot');fallback.name='empty';fallback.innerHTML='<i>Actual fallback</i>';root.append(fallback);
if(fallback.assignedNodes().length||fallback.assignedElements({flatten:true})[0].localName!=='i')throw Error('flatten fallback');
const lightSlot=document.createElement('slot');lightSlot.innerHTML='<b>Light slot content</b>';host.append(lightSlot);if(!slots[0].assignedNodes({flatten:true}).includes(lightSlot))throw Error('light slot flattened incorrectly');
let signalled=0;slots[0].addEventListener('slotchange',()=>{if(++signalled!==1)throw Error('duplicate slotchange');fetch('/distribution-verified');});`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><sample-widget><button id="plain">Plain</button><button id="named" slot="actions">Named</button><button id="missing" slot="missing">Missing</button></sample-widget></body>`)})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/distribution-verified" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestSlotInteractionVisibility(t *testing.T) {
	for _, tc := range []struct {
		name, light, shadow string
		want                bool
	}{
		{"default", `<button>Run</button>`, `<slot></slot>`, true},
		{"named", `<button slot="actions">Run</button>`, `<slot name="actions"></slot>`, true},
		{"unassigned", `<button slot="missing">Run</button>`, `<slot></slot>`, false},
		{"hidden-light", `<button hidden>Run</button>`, `<slot></slot>`, false},
		{"hidden-slot", `<button>Run</button>`, `<slot hidden></slot>`, false},
		{"inert-slot", `<button>Run</button>`, `<slot inert></slot>`, false},
		{"slot-inline-style", `<button>Run</button>`, `<slot style="display:none"></slot>`, false},
		{"replaced-fallback", `<span>Assigned</span>`, `<slot><button>Fallback</button></slot>`, false},
		{"active-fallback", ``, `<slot><button>Fallback</button></slot>`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte(`export const routes=[];const host=document.querySelector('sample-widget'),root=host.attachShadow({mode:'open'});root.innerHTML='` + tc.shadow + `';for(const button of Array.from(host.querySelectorAll('button')).concat(Array.from(root.querySelectorAll('button'))))button.addEventListener('click',()=>fetch('/actual-click'));`)
			got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><sample-widget>` + tc.light + `</sample-widget></body>`), ExploreInteractions: true})
			want := 0
			if tc.want {
				want = 1
			}
			if err != nil || len(got.Requests) != want {
				t.Fatalf("result=%+v err=%v", got, err)
			}
		})
	}
}

func TestSlottedEventPathAndCancellation(t *testing.T) {
	src := []byte(`export const routes=[];const host=document.querySelector('sample-widget'),root=host.attachShadow({mode:'open'});root.innerHTML='<slot></slot>';
const slot=root.querySelector('slot'),link=host.querySelector('a');let custom=0;
slot.addEventListener('check',event=>{if(event.target!==link||!event.composedPath().includes(slot))throw Error('slot event target');});
host.addEventListener('check',event=>{if(event.target!==link)throw Error('light target retargeted');custom++;});
link.dispatchEvent(new Event('check',{bubbles:true}));if(custom!==1)throw Error('slotted non-composed event missing');
slot.addEventListener('click',event=>event.preventDefault());`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><sample-widget><a href="/must-not-navigate">Open</a></sample-widget></body>`), ExploreInteractions: true})
	if err != nil || len(got.Requests) != 0 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestClosedSlotAssignmentAndManualBoundary(t *testing.T) {
	src := []byte(`export const routes=[];const host=document.querySelector('sample-widget'),root=host.attachShadow({mode:'closed'});root.innerHTML='<slot></slot>';
const child=host.querySelector('button'),slot=root.querySelector('slot');if(child.assignedSlot!==null||slot.assignedElements()[0]!==child)throw Error('closed slot exposure');
const other=document.createElement('other-widget');let rejected=false;try{other.attachShadow({mode:'open',slotAssignment:'manual'});}catch(error){rejected=true;}if(!rejected||other.shadowRoot)throw Error('manual assignment silently accepted');fetch('/verified');`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><sample-widget><button>Run</button></sample-widget></body>`)})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/verified" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestSlotChangeTracksFallbackMutations(t *testing.T) {
	src := []byte(`export const routes=[];async function run(){
const host=document.querySelector('sample-widget'),root=host.attachShadow({mode:'open'});root.innerHTML='<slot name="actions"></slot>';
const slot=root.querySelector('slot');let count=0;slot.addEventListener('slotchange',()=>count++);const tick=()=>new Promise(resolve=>setTimeout(resolve,0));
await tick();if(count!==0)throw Error('initial signal');
slot.append(document.createElement('button'));await tick();if(count!==1)throw Error('fallback append');
slot.firstChild.textContent='Run';await tick();if(count!==1)throw Error('descendant mutation signalled');
slot.append(document.createComment('not slottable'));await tick();if(count!==1)throw Error('comment signalled');
slot.textContent='fallback';await tick();if(count!==2)throw Error('fallback replace');
slot.firstChild.data='changed';await tick();if(count!==2)throw Error('text data signalled');
const button=document.createElement('button');button.slot='actions';host.append(button);await tick();if(count!==3)throw Error('assignment');
slot.append(document.createElement('i'));await tick();if(count!==3)throw Error('inactive fallback signalled');
button.remove();await tick();if(count!==4)throw Error('unassignment');fetch('/verified');}run();`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><sample-widget></sample-widget></body>`)})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/verified" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestSlotChangeCoalescesTransientReassignment(t *testing.T) {
	src := []byte(`export const routes=[];async function run(){
const host=document.querySelector('sample-widget'),root=host.attachShadow({mode:'open'});root.innerHTML='<slot name="actions"></slot>';const slot=root.querySelector('slot'),button=host.querySelector('button');const tick=()=>new Promise(resolve=>setTimeout(resolve,0));await tick();let count=0;slot.addEventListener('slotchange',()=>count++);
button.slot='temporary';button.slot='actions';await tick();if(count!==1)throw Error('transient assignment was lost');
slot.name='temporary';slot.name='actions';await tick();if(count!==2)throw Error('transient slot name was lost');
const added=document.createElement('button');added.slot='actions';host.append(added);added.remove();await tick();if(count!==3)throw Error('transient insertion was lost');
button.setAttribute('title','unrelated');await tick();if(count!==3)throw Error('unrelated attribute signalled');fetch('/verified');}run();`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><sample-widget><button slot="actions">Run</button></sample-widget></body>`)})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/verified" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}
