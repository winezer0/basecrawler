package routeexec

import (
	"strings"
	"testing"
	"time"
)

func TestShadowStyleScopeIsolationAndVisibility(t *testing.T) {
	for _, tc := range []struct {
		name, documentCSS, shadowCSS, class, hostStyle string
		want                                           bool
	}{
		{"document-does-not-hide-shadow", `button{display:none}`, `button{display:inline-block}`, "", "", true},
		{"shadow-display-hidden", "", `button{display:none}`, "", "", false},
		{"shadow-class-hidden", "", `.gone{display:none}`, "gone", "", false},
		{"shadow-visibility-hidden", "", `.muted{visibility:hidden}`, "muted", "", false},
		{"inline-override", "", `button{display:none}`, "", "", true},
		{"host-display-hidden", "", `button{display:inline-block}`, "", "display:none", false},
		{"host-inherited-visibility", "", `button{display:inline-block}`, "", "visibility:hidden", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inline := ""
			if tc.name == "inline-override" {
				inline = ` style="display:inline-block"`
			}
			src := []byte(`export const routes=[];const host=document.querySelector('sample-widget'),root=host.attachShadow({mode:'open'});root.innerHTML='<style>` + tc.shadowCSS + `</style><button class="` + tc.class + `"` + inline + `>Run</button>';root.querySelector('button').addEventListener('click',()=>fetch('/actual'));`)
			got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<style>` + tc.documentCSS + `</style><body><sample-widget style="` + tc.hostStyle + `"></sample-widget></body>`), ExploreInteractions: true})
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

func TestShadowStylesDoNotLeakAcrossRoots(t *testing.T) {
	src := []byte(`export const routes=[];
const first=document.querySelector('first-widget'),second=document.querySelector('second-widget');
first.attachShadow({mode:'open'}).innerHTML='<style>button{display:none}</style><button>Hidden</button>';
second.attachShadow({mode:'open'}).innerHTML='<style>button{display:inline-block}</style><button>Visible</button>';
first.shadowRoot.querySelector('button').addEventListener('click',()=>fetch('/must-not-send'));
second.shadowRoot.querySelector('button').addEventListener('click',()=>fetch('/actual'));
const light=document.querySelector('#light');if(getComputedStyle(light).display==='none')throw Error('shadow style escaped');`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><first-widget></first-widget><second-widget></second-widget><button id="light">Light</button></body>`), ExploreInteractions: true})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/actual" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestShadowStyleMutationInvalidatesCache(t *testing.T) {
	src := []byte(`export const routes=[];const host=document.querySelector('sample-widget'),root=host.attachShadow({mode:'open'});root.innerHTML='<style>.gone{display:none}</style><button class="gone">Run</button>';
const button=root.querySelector('button'),style=root.querySelector('style');if(getComputedStyle(button).display!=='none')throw Error('initial style');
button.className='';if(getComputedStyle(button).display==='none')throw Error('class cache');style.textContent='button{display:none}';if(getComputedStyle(button).display!=='none')throw Error('sheet cache');
style.remove();if(getComputedStyle(button).display==='none')throw Error('removed sheet cache');fetch('/verified');`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><sample-widget></sample-widget></body>`)})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestUnsupportedShadowSelectorsRemainExplicit(t *testing.T) {
	for _, css := range []string{`:host{display:none}`, `::slotted(button){display:none}`} {
		src := []byte(`export const routes=[];const host=document.querySelector('sample-widget'),root=host.attachShadow({mode:'open'});root.innerHTML='<style>` + css + `</style><slot></slot>';host.querySelector('button').addEventListener('click',()=>fetch('/must-not-send'));`)
		got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><sample-widget><button>Run</button></sample-widget></body>`), ExploreInteractions: true})
		if err == nil || len(got.Requests) != 0 {
			t.Fatalf("css=%s result=%+v err=%v", css, got, err)
		}
	}
}

func TestShadowStyleRuleBudgetIsGlobal(t *testing.T) {
	src := []byte(`export const routes=[];for(const host of document.querySelectorAll('sample-widget')){const root=host.attachShadow({mode:'open'});root.innerHTML='<style>'+'.x{display:block}'.repeat(11000)+'</style><button>Run</button>';root.querySelector('button').addEventListener('click',()=>fetch('/must-not-send'));}`)
	got, err := ExtractByExec(src, ExecOptions{Timeout: 10 * time.Second, DocumentURL: "https://example.test/", DocumentHTML: []byte(`<body><sample-widget></sample-widget><sample-widget></sample-widget></body>`), ExploreInteractions: true})
	if err == nil || !strings.Contains(err.Error(), "CSS rule limit") || len(got.Requests) != 0 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestShadowStyleNodeMovesBetweenScopes(t *testing.T) {
	src := []byte(`export const routes=[];
const first=document.querySelector('first-widget').attachShadow({mode:'open'}),second=document.querySelector('second-widget').attachShadow({mode:'open'});
first.innerHTML='<button>First</button>';second.innerHTML='<button>Second</button>';
const a=first.querySelector('button'),b=second.querySelector('button'),light=document.querySelector('#light'),sheet=document.querySelector('style');
function hidden(node){return getComputedStyle(node).display==='none';}
if(hidden(a)||hidden(b)||!hidden(light))throw Error('initial document scope');
first.append(sheet);if(!hidden(a)||hidden(b)||hidden(light))throw Error('document to shadow cache');
second.append(sheet);if(hidden(a)||!hidden(b)||hidden(light))throw Error('between shadow roots cache');
document.head.append(sheet);if(hidden(a)||hidden(b)||!hidden(light))throw Error('shadow to document cache');
sheet.remove();if(hidden(a)||hidden(b)||hidden(light))throw Error('removed sheet cache');fetch('/verified');`)
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<head><style>button{display:none}</style></head><body><first-widget></first-widget><second-widget></second-widget><button id="light">Light</button></body>`)})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/verified" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}
