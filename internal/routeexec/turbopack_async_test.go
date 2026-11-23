package routeexec

import (
	"errors"
	"strings"
	"testing"
)

func TestTurbopackAsyncLoaderImportsSelectedModule(t *testing.T) {
	for _, id := range []string{`21`, `"loader-id"`} {
		src := []byte(`globalThis.TURBOPACK=[["main",1,c=>{
  Promise.all([c.A(` + id + `),c.A(` + id + `)]).then(([a,b])=>{
    if(a.run!==b.run)throw Error("inconsistent imports");a.run();
  });
},` + id + `,c=>{c.v(importModule=>c.l("/assets/lazy.js").then(()=>importModule(3)));},
99,c=>{fetch("/unselected");}]];TURBOPACK.push({otherChunks:[],runtimeModuleIds:[1]});`)
		got, err := ExtractByExec(src, ExecOptions{SourceURL: "https://example.test/main.js", Modules: map[string][]byte{
			"https://example.test/assets/lazy.js": []byte(`TURBOPACK.push(["lazy",3,c=>{const run=()=>fetch("/"+["loaded","api"].join("-"));c.s(["run",()=>run]);}]);`),
		}})
		if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/loaded-api" {
			t.Fatalf("loader=%s result=%+v err=%v", id, got, err)
		}
	}
}

func TestTurbopackAsyncLoaderMissingChunkIsPending(t *testing.T) {
	src := []byte(`globalThis.TURBOPACK=[["main",1,c=>{Promise.resolve().then(()=>c.A(2)).then(()=>fetch("/must-not-run"));},2,c=>{c.v(importModule=>c.l("/assets/missing.js").then(()=>importModule(3)));}]];TURBOPACK.push({otherChunks:[],runtimeModuleIds:[1]});`)
	got, err := ExtractByExec(src, ExecOptions{SourceURL: "https://example.test/main.js"})
	if !errors.Is(err, ErrDependencyPending) || len(got.Requests) != 0 || len(got.Chunks) != 1 || got.Chunks[0].Path != "https://example.test/assets/missing.js" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestTurbopackAsyncLoaderPreservesErrors(t *testing.T) {
	for _, test := range []struct{ loader, after, want string }{
		{`c.v(()=>Promise.reject(new Error("loader failed")));`, `.catch(e=>fetch("/caught-"+e.message));`, ""},
		{`c.v(()=>Promise.reject(new Error("loader failed")));`, `;`, "loader failed"},
		{`c.v(42);`, `;`, "TypeError"},
	} {
		src := []byte(`globalThis.TURBOPACK=[["main",1,c=>{c.A(2)` + test.after + `},2,c=>{` + test.loader + `}]];TURBOPACK.push({otherChunks:[],runtimeModuleIds:[1]});`)
		got, err := ExtractByExec(src, ExecOptions{})
		if test.want == "" {
			if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/caught-loader failed" {
				t.Fatalf("result=%+v err=%v", got, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), test.want) || len(got.Requests) != 0 {
			t.Fatalf("result=%+v err=%v", got, err)
		}
	}
}
