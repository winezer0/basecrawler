package routeexec

import (
	"errors"
	"strings"
	"testing"
)

func TestObservedModuleBootstrapPrecedesDependencyEvaluation(t *testing.T) {
	for _, sourceURL := range []string{"https://example.test/page#basecrawler-html-module-entry", "https://example.test/assets/main.js"} {
		t.Run(sourceURL, func(t *testing.T) {
			opts := ExecOptions{SourceURL: sourceURL, DocumentURL: "https://example.test/page", DocumentHTML: []byte(`<script type="module" src="/assets/main.js"></script><script>window.__NUXT__={config:{app:{buildId:"actual-build",baseURL:"/mount/",buildAssetsDir:"/custom/"}}};</script>`), Modules: map[string][]byte{
				"https://example.test/assets/main.js": []byte(`export const routes=[];fetch(window.__NUXT__.config.app.baseURL+window.__NUXT__.config.app.buildId);`),
			}}
			source := opts.Modules["https://example.test/assets/main.js"]
			if strings.Contains(sourceURL, "#") {
				source = []byte(`import "https://example.test/assets/main.js";`)
			}
			got, err := ExtractByExec(source, opts)
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/mount/actual-build" {
				t.Fatalf("requests=%+v", got.Requests)
			}
		})
	}
}

func TestObservedBootstrapLoadsMappedLazyHandlersAndPreservesQueries(t *testing.T) {
	opts := ExecOptions{
		SourceURL: "https://example.test/site/#basecrawler-html-module-entry", DocumentURL: "https://example.test/site/", ExploreInteractions: true,
		DocumentHTML: []byte(`<script type="importmap">{"imports":{"#handlers":"./components/actions.js"}}</script><script type="module" src="./boot.js"></script><button id="load" data-root="service" data-name="items">Load</button><button id="next" data-root="service" data-name="pages">Next</button><script>window.__NUXT__={config:{app:{buildId:"real-build",baseURL:"/site/"}}};</script>`),
		Modules: map[string][]byte{
			"https://example.test/site/boot.js":               []byte(`if(window.__NUXT__.config.app.buildId!=='real-build')throw Error('context');import('#handlers');function poll(){setTimeout(poll,60000);}setTimeout(poll,60000);`),
			"https://example.test/site/components/actions.js": []byte(`let page=1;const load=document.getElementById('load'),next=document.getElementById('next');load.onclick=()=>fetch('/'+load.dataset.root+'/'+load.dataset.name+'?origin=control');next.onclick=()=>{page++;fetch('/'+next.dataset.root+'/'+next.dataset.name+'?page='+page);};export const installed=true;`),
		},
	}
	got, err := ExtractByExec([]byte(`import 'https://example.test/site/boot.js';`), opts)
	if !errors.Is(err, ErrVirtualTimeWindow) {
		t.Fatalf("background polling must remain bounded: %v", err)
	}
	want := map[string]bool{"https://example.test/service/items?origin=control": true, "https://example.test/service/pages?page=2": true}
	if len(got.Requests) != len(want) {
		t.Fatalf("requests=%+v", got.Requests)
	}
	for _, request := range got.Requests {
		if !want[request.Raw] || request.Method != "GET" || request.Evidence != "executed-request-call" {
			t.Fatalf("unexpected request=%+v", request)
		}
		delete(want, request.Raw)
	}
}

func TestObservedModuleBootstrapSelectsActiveClassicScriptsInOrder(t *testing.T) {
	opts := ExecOptions{SourceURL: "https://example.test/entry.js", DocumentURL: "https://example.test/", DocumentHTML: []byte(`<script>window.order=[1];</script><template><script>throw Error('inert');</script></template><noscript><script>throw Error('inert');</script></noscript><script type="application/json">throw Error('data');</script><script src="/external.js">throw Error('external body');</script><script nomodule>throw Error('nomodule');</script><script type="module" src="/entry.js"></script><script type="text/javascript">window.order.push(2);</script>`)}
	got, err := ExtractByExec([]byte(`export const routes=[];if(window.order.join(',')!=='1,2')throw Error('order');fetch('/ordered');`), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/ordered" {
		t.Fatalf("requests=%+v", got.Requests)
	}
}

func TestObservedModuleBootstrapDoesNotExecuteUnrelatedHTMLScripts(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];fetch('/only');`), ExecOptions{SourceURL: "https://example.test/other.js", DocumentURL: "https://example.test/", DocumentHTML: []byte(`<script>throw Error('unrelated');</script><script type="module" src="/entry.js"></script>`)})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/only" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestObservedModuleBootstrapReportsScriptFailure(t *testing.T) {
	_, err := ExtractByExec([]byte(`export const routes=[];fetch('/must-not-run');`), ExecOptions{SourceURL: "https://example.test/entry.js", DocumentURL: "https://example.test/", DocumentHTML: []byte(`<script>throw Error('bootstrap failure');</script><script type="module" src="/entry.js"></script>`)})
	if err == nil || !strings.Contains(err.Error(), "bootstrap failure") {
		t.Fatalf("err=%v", err)
	}
}
