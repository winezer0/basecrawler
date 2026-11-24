package routeexec

import (
	"strings"
	"testing"
)

func TestTurbopackAssetExportUsesObservedContext(t *testing.T) {
	for _, test := range []struct {
		name, prefix, suffix, source string
		modules                      map[string][]byte
	}{
		{name: "plain", source: "https://example.test/chunks/main.js"},
		{name: "script-query", suffix: "?deployment=script", source: "https://example.test/chunks/main.js?deployment=script"},
		{name: "override", prefix: `self.TURBOPACK_ASSET_SUFFIX='?deployment=explicit';`, suffix: "?deployment=explicit", source: "https://example.test/chunks/main.js?deployment=script"},
		{name: "runtime-query", suffix: "?deployment=runtime", source: "https://example.test/chunks/main.js", modules: map[string][]byte{"https://example.test/runtime.js?deployment=runtime": []byte(`function registerChunk(){};let base=typeof TURBOPACK_CHUNK_BASE_PATH==='string'?TURBOPACK_CHUNK_BASE_PATH:'/relocated/';`)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, asset := range []string{"/assets/icon.svg", "/relocated/logo.svg"} {
				js := test.prefix + `globalThis.TURBOPACK=[['main',1,c=>{const raw=c.r(2),ns=c.i(2);if(raw!==` + "`" + asset + test.suffix + "`" + `||ns.default!==raw)throw Error('asset export');fetch('/selected?asset='+encodeURIComponent(raw));},2,c=>{c.q(` + "`" + asset + "`" + `);},3,c=>{c.q('/unused.svg');}]];TURBOPACK.push({otherChunks:[],runtimeModuleIds:[1]});`
				got, err := ExtractByExec([]byte(js), ExecOptions{SourceURL: test.source, Modules: test.modules})
				if err != nil || len(got.Requests) != 1 || !strings.HasPrefix(got.Requests[0].Raw, "/selected?asset=") || len(got.Chunks) != 0 {
					t.Fatalf("result=%+v err=%v", got, err)
				}
			}
		})
	}
}

func TestTurbopackAssetExportAlternateModuleAndNoAutomaticRequest(t *testing.T) {
	js := `globalThis.TURBOPACK=[['main',1,c=>{c.r(2);if(c.r(4)!=='/media/a.svg')throw Error('destination');},2,c=>{c.q('/media/a.svg',4);}]];TURBOPACK.push({otherChunks:[],runtimeModuleIds:[1]});`
	got, err := ExtractByExec([]byte(js), ExecOptions{})
	if err != nil || len(got.Requests) != 0 || len(got.Chunks) != 0 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}
