package routeexec

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestUnhandledRejectionRetainsInitializationStack(t *testing.T) {
	_, err := ExtractByExec([]byte(`export const routes=[];function initialize(){Object.keys(undefined)}Promise.resolve().then(initialize);`), ExecOptions{SourceURL: "https://example.test/bootstrap.js"})
	if err == nil || !strings.Contains(err.Error(), "initialize") {
		t.Fatalf("initialization stack lost: %v", err)
	}
}

func TestKnownMissingModuleStopsWithoutInventedFallbackRequests(t *testing.T) {
	dependencies := []string{}
	got, err := ExtractByExec([]byte(`export const routes=[]; fetch('/before');try{require('./missing.js')}catch(e){fetch('/invented')}fetch('/after');`), ExecOptions{SourceURL: "https://example.test/main.js", OnDependency: func(s string) { dependencies = append(dependencies, s) }})
	if !errors.Is(err, ErrDependencyPending) {
		t.Fatalf("missing dependency not preserved: %v", err)
	}
	if len(dependencies) != 1 || dependencies[0] != "https://example.test/missing.js" {
		t.Fatalf("dependencies=%v", dependencies)
	}
	for _, request := range got.Requests {
		if strings.Contains(request.Raw, "invented") || strings.Contains(request.Raw, "after") {
			t.Fatalf("fabricated fallback ran: %+v", got)
		}
	}
	if len(got.Requests) != 1 || !strings.Contains(got.Requests[0].Raw, "before") {
		t.Fatalf("earlier evidence lost: %+v", got)
	}
}

func TestModuleBudgetStopPreservesEarlierEvidence(t *testing.T) {
	modules := map[string][]byte{}
	for i := 0; i < 17; i++ {
		modules[fmt.Sprintf("https://example.test/m%d.js", i)] = []byte(`export const ready=true;`)
	}
	source := "export const routes=[];fetch('/before');"
	for i := 0; i < 17; i++ {
		source += fmt.Sprintf("require('./m%d.js');", i)
	}
	source += "fetch('/after');"
	got, err := ExtractByExec([]byte(source), ExecOptions{SourceURL: "https://example.test/main.js", Modules: modules})
	if !errors.Is(err, ErrModuleDependencyLimit) {
		t.Fatalf("budget not preserved: %v", err)
	}
	if len(got.Requests) != 1 || !strings.Contains(got.Requests[0].Raw, "before") {
		t.Fatalf("evidence=%+v", got)
	}
}

func TestTimeoutDiagnosticRetainsInterruptedSource(t *testing.T) {
	diagnostics := make(chan string, 1)
	_, err := ExtractByExec([]byte(`export const routes=[];while(true){}`), ExecOptions{SourceURL: "https://example.test/loop.js", Timeout: 500 * time.Millisecond, OnRuntimeDiagnostic: func(kind, message string) {
		if kind == "execution_timeout" {
			diagnostics <- message
		}
	}})
	if !errors.Is(err, ErrTimeLimit) {
		t.Fatalf("timeout=%v", err)
	}
	select {
	case diagnostic := <-diagnostics:
		if !strings.Contains(diagnostic, "loop.js") {
			t.Fatalf("diagnostic=%s", diagnostic)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout stack not reported")
	}
}

func TestMissingAsyncModuleDoesNotRunFabricatedRejectionFallback(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];Promise.resolve().then(()=>require('./missing.js')).catch(()=>fetch('/invented'));fetch('/before');`), ExecOptions{SourceURL: "https://example.test/main.js"})
	if !errors.Is(err, ErrDependencyPending) {
		t.Fatalf("error=%v", err)
	}
	if len(got.Requests) != 1 || !strings.Contains(got.Requests[0].Raw, "before") {
		t.Fatalf("fabricated request or lost evidence: %+v", got)
	}
}

func TestStoppedLazyDependencyKeepsItsParentURL(t *testing.T) {
	got, err := ExtractByExec([]byte(`import {routes} from './dir/routes.js';export {routes};`), ExecOptions{SourceURL: "https://example.test/main.js", Modules: map[string][]byte{"https://example.test/dir/routes.js": []byte(`export const routes=[{path:'/child',component:()=>import('./late.js')}];`)}})
	if !errors.Is(err, ErrDependencyPending) {
		t.Fatalf("error=%v", err)
	}
	if len(got.Routes) != 1 || got.Routes[0].Path != "/child" {
		t.Fatalf("routes lost: %+v", got)
	}
	found := false
	for _, chunk := range got.Chunks {
		if chunk.Path == "https://example.test/dir/late.js" || chunk.ID == "https://example.test/dir/late.js" {
			found = true
		}
		if chunk.Path == "https://example.test/late.js" || chunk.ID == "https://example.test/late.js" {
			t.Fatalf("wrong parent: %+v", got)
		}
	}
	if !found {
		t.Fatalf("dependency URL lost: %+v", got)
	}
}

func TestDefaultExportHelperWaitsForActualModule(t *testing.T) {
	source := []byte(`import attach from './helper.js';export const routes=attach({},[['routes',[{path:'/actual'}]]]).routes;`)
	opts := ExecOptions{SourceURL: "https://example.test/component.js"}
	blocked, err := ExtractByExec(source, opts)
	if !errors.Is(err, ErrDependencyPending) || len(blocked.Routes) != 0 {
		t.Fatalf("missing default export was fabricated: %+v %v", blocked, err)
	}
	opts.Modules = map[string][]byte{"https://example.test/helper.js": []byte(`export default (component,fields)=>{const target=component.__vccOpts||component;for(const [key,value] of fields){target[key]=value}return target};`)}
	ready, err := ExtractByExec(source, opts)
	if err != nil || len(ready.Routes) != 1 || ready.Routes[0].Path != "/actual" {
		t.Fatalf("real helper did not initialize: %+v %v", ready, err)
	}
}

func TestFirstUnavailableLazyModuleDoesNotDiscardSiblingImports(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[{path:'/a',component:()=>import('./a.js')},{path:'/b',component:()=>import('./b.js')}];`), ExecOptions{SourceURL: "https://example.test/dir/routes.js"})
	if !errors.Is(err, ErrDependencyPending) {
		t.Fatalf("error=%v", err)
	}
	found := map[string]bool{}
	for _, chunk := range got.Chunks {
		found[chunk.Path] = true
	}
	if !found["https://example.test/dir/a.js"] || !found["https://example.test/dir/b.js"] || len(got.Routes) != 2 {
		t.Fatalf("sibling metadata lost: %+v", got)
	}
}
