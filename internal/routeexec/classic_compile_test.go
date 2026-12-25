package routeexec

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestClassicAsyncGeneratorPreservesDocumentGlobals(t *testing.T) {
	opts := ExecOptions{SourceURL: "https://example.test/#basecrawler-html-classic-entry", DocumentURL: "https://example.test/",
		DocumentHTML: []byte(`<script src="/first.js"></script><script>if(shared!==7||globalThis.shared!==7||lexical!==9)throw Error('globals');consume();</script>`),
		Modules: map[string][]byte{"https://example.test/first.js": []byte(`var shared=7;let lexical=9;if(this!==globalThis)throw Error('this');
async function* items(){yield '/api/one';yield '/api/two';}
async function consume(){for await(const path of items())fetch(path);}`)},
	}
	got, err := ExtractByExec([]byte(`export const documentEntry=true;`), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 2 || got.Requests[0].Raw != "https://example.test/api/one" || got.Requests[1].Raw != "https://example.test/api/two" {
		t.Fatalf("lost generator/order: %+v", got.Requests)
	}
}

func TestClassicAsyncGeneratorChunk(t *testing.T) {
	got, err := ExtractByExec([]byte(`self.webpackChunkExample.push([[1],{1:(module)=>{module.exports={routes:[]};
async function* items(){yield '/api/observed';}
(async()=>{for await(const path of items())fetch(path);})();
async function* unused(){yield fetch('/must-not-run');}
}}]);`), ExecOptions{SourceURL: "https://example.test/chunk.js"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 || got.Requests[0].Raw != "/api/observed" {
		t.Fatalf("unexpected requests: %+v", got.Requests)
	}
}

func TestClassicLoweringRetainsErrorsAndLimits(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		timeout      time.Duration
		want         error
	}{
		{"syntax", `async function* items(){yield 1;} let = ;`, time.Second, nil},
		{"runtime", `async function* items(){yield 1;} throw Error('sentinel');`, time.Second, nil},
		{"timeout", `async function* items(){while(true){}}items().next();`, 50 * time.Millisecond, ErrTimeLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ExtractByExec([]byte(`export const documentEntry=true;`), ExecOptions{
				SourceURL: "https://example.test/#basecrawler-html-classic-entry", DocumentURL: "https://example.test/", Timeout: tc.timeout,
				DocumentHTML: []byte(`<script>` + tc.source + `</script>`),
			})
			if err == nil {
				t.Fatal("error suppressed")
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("wrong limit: %v", err)
			}
			if tc.name == "runtime" && !strings.Contains(err.Error(), "sentinel") {
				t.Fatal(err)
			}
		})
	}
}
