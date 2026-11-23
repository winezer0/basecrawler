package routeexec

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestTurbopackDependencyLimitsCanBeRaisedForOfflineReplay(t *testing.T) {
	modules := map[string][]byte{}
	paths := []string{}
	for i := 0; i < 17; i++ {
		path := fmt.Sprintf("https://example.test/chunk-%d.js", i)
		paths = append(paths, fmt.Sprintf("%q", path))
		modules[path] = []byte(`globalThis.dependencyLoads=(globalThis.dependencyLoads||0)+1;`)
	}
	src := []byte(`globalThis.TURBOPACK=[["main",1,c=>{fetch("/loaded-"+globalThis.dependencyLoads)}]];TURBOPACK.push({otherChunks:[` + strings.Join(paths, ",") + `],runtimeModuleIds:[1]});`)
	for _, test := range []struct {
		name         string
		count, bytes int
		success      bool
	}{
		{"default", 0, 0, false}, {"raised", 17, 4 << 20, true}, {"byte-bound", 17, 10, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := ExtractByExec(src, ExecOptions{SourceURL: "https://example.test/main.js", Modules: modules, MaxDependencyModules: test.count, MaxDependencyBytes: test.bytes})
			if test.success {
				if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/loaded-17" {
					t.Fatalf("%+v %v", got, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "dependency execution limit") {
				t.Fatalf("expected bounded execution: %v", err)
			}
		})
	}
}

func TestDocumentPlaceholderAccessIsReportedWithoutClaimingDOMSupport(t *testing.T) {
	seen := map[string]string{}
	src := []byte(`globalThis.TURBOPACK=[["main",1,c=>{document.nodeType;document.nodeType;document.querySelector("a");}]];TURBOPACK.push({otherChunks:[],runtimeModuleIds:[1]});`)
	_, err := ExtractByExec(src, ExecOptions{OnEnvironmentGap: func(operation, stack string) {
		if _, ok := seen[operation]; ok {
			t.Errorf("duplicate %s", operation)
		}
		seen[operation] = stack
	}})
	if err != nil || len(seen) != 2 || !strings.Contains(seen["document.nodeType"], "__turboModule") {
		t.Fatalf("gaps=%v err=%v", seen, err)
	}
}

func TestTurbopackExecutesOnlyObservedEntryAndDependencies(t *testing.T) {
	src := []byte(`(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push(["static/chunks/main.js",
  (()=>{"use strict";return [7,c=>{const dep=c.i(8);const target=new URL(dep.path,location.href);target.searchParams.set("_rsc",["computed","value"].join("-"));fetch(new Request(target,{headers:new Headers([["Rsc","1"],["Next-Url",location.pathname]])}));},
  99,c=>{fetch("/unreferenced-module");}];})()]);
globalThis.TURBOPACK.push([undefined,{otherChunks:["static/chunks/dependency.js"],runtimeModuleIds:[7,7]}]);`)
	got, err := ExtractByExec(src, ExecOptions{
		SourceURL: "https://example.test/_assets/static/chunks/main.js", DocumentURL: "https://example.test/origin",
		Modules: map[string][]byte{"https://example.test/_assets/static/chunks/dependency.js": []byte(`(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push(["static/chunks/dependency.js",8,c=>{const path="/"+["actual","route"].join("-");c.s(["path",()=>path]);}]);`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/actual-route?_rsc=computed-value" || got.Requests[0].Kind != "rsc" || got.Requests[0].Headers["next-url"] != "/origin" {
		t.Fatalf("requests=%+v", got.Requests)
	}
	if !LooksExecutable(src) {
		t.Fatal("Turbopack bootstrap rejected by execution guard")
	}
}

func TestTurbopackMissingDependencyStopsEntry(t *testing.T) {
	src := []byte(`(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push(["main.js",1,c=>{fetch("/must-not-run");}]);globalThis.TURBOPACK.push([undefined,{otherChunks:["/missing.js"],runtimeModuleIds:[1]}]);`)
	got, err := ExtractByExec(src, ExecOptions{SourceURL: "https://example.test/main.js"})
	if err == nil || !strings.Contains(err.Error(), "not downloaded") || len(got.Requests) != 0 {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestTurbopackCommonJSAndCircularDependencies(t *testing.T) {
	src := []byte(`(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push(["main.js",
1,(c,m,e)=>{e.suffix="real";const b=c.r(2);fetch("/"+b.value);},
2,(c,m,e)=>{e.value=c.r(1).suffix+"-cycle";},
3,c=>{fetch("/never");}]);
globalThis.TURBOPACK.push([undefined,{otherChunks:[],runtimeModuleIds:[1]}]);`)
	got, err := ExtractByExec(src, ExecOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 || got.Requests[0].Raw != "/real-cycle" {
		t.Fatalf("requests=%+v", got.Requests)
	}
}

func TestTurbopackRejectsUnobservedOrAmbiguousChunk(t *testing.T) {
	for _, test := range []struct {
		name, path string
		modules    map[string][]byte
	}{
		{"cross-origin", "https://other.test/chunk.js", map[string][]byte{"https://other.test/chunk.js": []byte(`fetch("/bad");`)}},
		{"ambiguous", "static/chunk.js", map[string][]byte{"https://example.test/a/static/chunk.js": []byte(`fetch("/bad");`), "https://example.test/b/static/chunk.js": []byte(`fetch("/bad");`)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			src := []byte(`(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push([undefined,{otherChunks:["` + test.path + `"],runtimeModuleIds:[1]}]);`)
			got, err := ExtractByExec(src, ExecOptions{SourceURL: "https://example.test/main.js", Modules: test.modules})
			if err == nil || len(got.Requests) != 0 {
				t.Fatalf("result=%+v err=%v", got, err)
			}
		})
	}
}

func TestTurbopackRegistrationRequiresObservedEntry(t *testing.T) {
	src := []byte(`(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push(["main.js",1,c=>{fetch("/never");}]);`)
	got, err := ExtractByExec(src, ExecOptions{})
	if !errors.Is(err, ErrSkipExec) || len(got.Requests) != 0 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestTurbopackExecutionHonorsDeadline(t *testing.T) {
	src := []byte(`(self.TURBOPACK||(self.TURBOPACK=[])).push(["main.js",1,c=>{while(true){}}]);self.TURBOPACK.push({otherChunks:[],runtimeModuleIds:[1]});`)
	_, err := ExtractByExec(src, ExecOptions{Timeout: 50 * time.Millisecond})
	if !errors.Is(err, ErrTimeLimit) {
		t.Fatalf("expected execution timeout, got %v", err)
	}
}

func TestTurbopackUnsupportedOperationPreservesReachedRequests(t *testing.T) {
	src := []byte(`(self.TURBOPACK||(self.TURBOPACK=[])).push(["main.js",1,c=>{fetch("/reached");c.unsupported();fetch("/not-reached");}]);self.TURBOPACK.push({otherChunks:[],runtimeModuleIds:[1]});`)
	got, err := ExtractByExec(src, ExecOptions{})
	if err == nil || !strings.Contains(err.Error(), "unsupported Turbopack context") || len(got.Requests) != 1 || got.Requests[0].Raw != "/reached" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestTurbopackModuleContextLoadsOnlySelectedEntry(t *testing.T) {
	src := []byte(`(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push(["main.js",
1,c=>{const context=c.f(["chosen",2,"unused",3]);if(context.resolve("chosen?x")!==2||context.keys().length!==2)throw Error("bad module context");fetch("/"+context("chosen").path);},
2,(c,m,e)=>{e.path="selected";},3,c=>{fetch("/never");}]);globalThis.TURBOPACK.push({otherChunks:[],runtimeModuleIds:[1]});`)
	got, err := ExtractByExec(src, ExecOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 || got.Requests[0].Raw != "/selected" {
		t.Fatalf("result=%+v", got)
	}
}

func TestTurbopackMergedLoadPreservesActualMissingURL(t *testing.T) {
	src := []byte(`(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push(["main.js",1,c=>{
Promise.resolve().then(()=>c.L(["/assets/merged.js",["static/one.js","static/two.js"],[10,20]]));
}]);globalThis.TURBOPACK.push({otherChunks:[],runtimeModuleIds:[1]});`)
	got, err := ExtractByExec(src, ExecOptions{SourceURL: "https://example.test/main.js"})
	if err == nil || !strings.Contains(err.Error(), "not downloaded") || len(got.Chunks) != 1 || got.Chunks[0].Path != "https://example.test/assets/merged.js" || len(got.Requests) != 0 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}
