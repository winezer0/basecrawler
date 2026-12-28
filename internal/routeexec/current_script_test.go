package routeexec

import (
	"errors"
	"strings"
	"testing"

	"github.com/dop251/goja"
)

func TestObservedClassicCurrentScriptTracksActualNodes(t *testing.T) {
	opts := ExecOptions{SourceURL: "https://example.test/page#basecrawler-html-classic-entry", DocumentURL: "https://example.test/page", DocumentBase: "https://example.test/assets/", DocumentHTML: []byte(`<main id="outer"><template><script>throw Error('inert')</script></template><script id="first">var firstNode=document.currentScript;let shared=7;if(firstNode.parentElement.id!=='outer')throw Error('wrong parent');Promise.resolve().then(()=>{if(document.currentScript!==null)throw Error('promise script leak');fetch('/promise')});setTimeout(()=>{if(document.currentScript!==null)throw Error('timer script leak');fetch('/timer')},0);</script><section id="inner"><script id="late" defer src="late.js"></script><script>if(shared!==7)throw Error('global binding lost');firstNode.parentNode.removeChild(firstNode);</script></section></main>`), Modules: map[string][]byte{"https://example.test/assets/late.js": []byte(`if(document.currentScript.id!=='late'||document.currentScript.parentElement.id!=='inner'||document.currentScript.src!=='https://example.test/assets/late.js')throw Error('script identity changed');fetch('/deferred');fetch(new URL('../api/'+document.currentScript.parentElement.id,document.currentScript.src).href);`)}}
	got, err := ExtractByExec([]byte(`export const entry=true;`), opts)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, r := range got.Requests {
		found[r.Raw] = true
	}
	for _, path := range []string{"promise", "timer", "deferred", "api/inner"} {
		if !found["https://example.test/"+path] {
			t.Fatalf("missing %s: %+v", path, got)
		}
	}
}

func TestModuleEntryClassicInitializationHasCurrentScript(t *testing.T) {
	opts := ExecOptions{SourceURL: "https://example.test/#basecrawler-html-module-entry", DocumentURL: "https://example.test/", DocumentHTML: []byte(`<script id="init">var observedId=document.currentScript.id;Promise.resolve().then(()=>{if(document.currentScript!==null)throw Error('async context leak')});</script><script type="module" src="/app.js"></script>`), Modules: map[string][]byte{"https://example.test/app.js": []byte(`if(document.currentScript!==null||observedId!=='init')throw Error('module context leak');export const routes=[{path:'/ready'}];`)}}
	got, err := ExtractByExec([]byte(`import {routes} from './app.js';export {routes};`), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Routes) != 1 || got.Routes[0].Path != "/ready" {
		t.Fatalf("routes=%+v", got)
	}
}

func TestClassicCurrentScriptClearsAfterException(t *testing.T) {
	vm := newExecutionRuntime()
	opts := ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<main><script></script></main>`)}.withDefaults()
	if _, err := vm.RunString(execPrelude); err != nil {
		t.Fatal(err)
	}
	if err := installDocumentDOM(vm, opts); err != nil {
		t.Fatal(err)
	}
	node := vm.Get("document").ToObject(vm).Get("scripts").ToObject(vm).Get("0")
	program, err := goja.Compile("script.js", `if(!document.currentScript.parentElement)throw Error('wrong node');throw Error('expected failure');`, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = runObservedClassicScript(vm, program, node); err == nil || !strings.Contains(err.Error(), "expected failure") {
		t.Fatalf("exception=%v", err)
	}
	value, err := vm.RunString(`document.currentScript===null`)
	if err != nil || !value.ToBoolean() {
		t.Fatalf("script context leaked: %v %v", value, err)
	}
}

func TestClassicEntryWithoutObservedDocumentRemainsPending(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const documentEntry=true;`), ExecOptions{SourceURL: "https://example.test/#basecrawler-html-classic-entry", DocumentURL: "https://example.test/"})
	if !errors.Is(err, ErrExecutionPending) || len(got.Requests) != 0 {
		t.Fatalf("missing document was fabricated: %+v %v", got, err)
	}
}
