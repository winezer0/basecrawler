package routeexec

import (
	"errors"
	"net/url"
	"testing"

	"github.com/dop251/goja"
)

func TestTurbopackRuntimeBaseUsesParsedConstant(t *testing.T) {
	for _, test := range []struct {
		name, source, override, want string
	}{
		{"minified-equality", `function registerChunk(){};let k="string"==typeof TURBOPACK_CHUNK_BASE_PATH?TURBOPACK_CHUNK_BASE_PATH:"/assets/";`, "", "https://example.test/assets/"},
		{"compact", `function registerChunk(){};let k="string"===typeof TURBOPACK_CHUNK_BASE_PATH?TURBOPACK_CHUNK_BASE_PATH:"/assets/";`, "", "https://example.test/assets/"},
		{"reverse", `function registerChunk(){};let k=typeof TURBOPACK_CHUNK_BASE_PATH === "string" ? TURBOPACK_CHUNK_BASE_PATH : "/deploy/chunks/";`, "", "https://example.test/deploy/chunks/"},
		{"override", `function registerChunk(){};let k="string"===typeof TURBOPACK_CHUNK_BASE_PATH?TURBOPACK_CHUNK_BASE_PATH:"/assets/";`, "/custom/", "https://example.test/custom/"},
		{"external", `function registerChunk(){};let k="string"===typeof TURBOPACK_CHUNK_BASE_PATH?TURBOPACK_CHUNK_BASE_PATH:"/assets/";`, "https://other.test/custom/", ""},
		{"comment", `function registerChunk(){};/* typeof TURBOPACK_CHUNK_BASE_PATH === "string" ? TURBOPACK_CHUNK_BASE_PATH : "/guess/" */`, "", ""},
		{"different-guard", `function registerChunk(){};let k=typeof TURBOPACK_CHUNK_BASE_PATH === "number" ? TURBOPACK_CHUNK_BASE_PATH : "/guess/";`, "", ""},
		{"query", `function registerChunk(){};let k="string"===typeof TURBOPACK_CHUNK_BASE_PATH?TURBOPACK_CHUNK_BASE_PATH:"/assets/?x=1";`, "", ""},
		{"conflicting", `function registerChunk(){};let k="string"===typeof TURBOPACK_CHUNK_BASE_PATH?TURBOPACK_CHUNK_BASE_PATH:"/one/",l="string"===typeof TURBOPACK_CHUNK_BASE_PATH?TURBOPACK_CHUNK_BASE_PATH:"/two/";`, "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			vm := goja.New()
			if test.override != "" {
				_ = vm.Set("TURBOPACK_CHUNK_BASE_PATH", test.override)
			}
			root, _ := url.Parse("https://example.test/page#entry")
			got := observedTurboBase(vm, root, map[string][]byte{"https://example.test/runtime.js": []byte(test.source)})
			value := ""
			if got != nil {
				value = got.String()
			}
			if value != test.want {
				t.Fatalf("got %q, want %q", value, test.want)
			}
		})
	}
}

func TestTurbopackAsyncMissingInternalChunkUsesObservedDeploymentBase(t *testing.T) {
	for _, base := range []string{"/assets/", "/moved/deployment/"} {
		src := []byte(`globalThis.TURBOPACK=[["main",1,c=>{Promise.resolve().then(()=>c.A(2));},2,c=>{c.v(importModule=>c.l("static/chunks/selected.js").then(()=>importModule(3)));}]];TURBOPACK.push({otherChunks:[],runtimeModuleIds:[1]});`)
		var parent, dependency string
		got, err := ExtractByExec(src, ExecOptions{
			SourceURL:        "https://example.test/page#entry",
			Modules:          map[string][]byte{"https://example.test/runtime.js": []byte(`function registerChunk(){};let k="string"===typeof TURBOPACK_CHUNK_BASE_PATH?TURBOPACK_CHUNK_BASE_PATH:` + `"` + base + `";`)},
			OnDependencyFrom: func(from, path string) { parent, dependency = from, path },
		})
		want := "https://example.test" + base + "static/chunks/selected.js"
		if !errors.Is(err, ErrDependencyPending) || len(got.Chunks) != 1 || got.Chunks[0].Path != want || dependency != want || parent != "https://example.test/page#entry" || len(got.Requests) != 0 {
			t.Fatalf("base=%s result=%+v dependency=%s parent=%s err=%v", base, got, dependency, parent, err)
		}
	}
}

func TestTurbopackChunkSuffixComesFromActualRuntimeURL(t *testing.T) {
	root, _ := url.Parse("https://example.test/page")
	vm := goja.New()
	modules := map[string][]byte{"https://example.test/runtime.js?deployment=actual": []byte(`function registerChunk(){};let k="string"==typeof TURBOPACK_CHUNK_BASE_PATH?TURBOPACK_CHUNK_BASE_PATH:"/assets/";`)}
	base := observedTurboBase(vm, root, modules)
	if base == nil || observedTurboChunkURL(base, "static/selected.js") != "https://example.test/assets/static/selected.js?deployment=actual" {
		t.Fatalf("base=%v", base)
	}
	_ = vm.Set("TURBOPACK_ASSET_SUFFIX", "?deployment=override")
	base = observedTurboBase(vm, root, modules)
	if base == nil || observedTurboChunkURL(base, "static/selected.js") != "https://example.test/assets/static/selected.js?deployment=override" {
		t.Fatalf("override base=%v", base)
	}
	if observedTurboChunkURL(base, "static/file?part.js") != "" {
		t.Fatal("unsupported filename must not become a query")
	}
}
