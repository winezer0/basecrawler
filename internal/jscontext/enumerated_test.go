package jscontext

import (
	"fmt"
	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"github.com/evanw/esbuild/pkg/api"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestGuardedFiniteDomainsDiscoverRequestTemplates(t *testing.T) {
	for _, deployment := range []struct{ host, prefix string }{{"https://one.invalid", "/resources/hashA/"}, {"https://two.invalid:8443", "/mounted/releaseB/"}} {
		document, _ := url.Parse(deployment.host + "/app/")
		src := fmt.Sprintf("const table={fr:[],de:[]};function setup(){const load=async language=>{if(!(language in table))return;const config=unknown(language),data=await $fetch(`%s${language}/messages.json`,{headers:config});};}", deployment.prefix)
		got := Extract([]byte(src), document, document)
		if len(got) != 2 {
			t.Fatalf("expected two explicit enum keys, got %+v", got)
		}
		for _, r := range got {
			if r.Source != "js-context:enum-request" || (!strings.Contains(r.Raw, "/fr/") && !strings.Contains(r.Raw, "/de/")) {
				t.Fatalf("unexpected enum discovery %+v", r)
			}
		}
	}
	document, _ := url.Parse("https://other.invalid/")
	got := Extract([]byte("const kinds={alpha:1};function query(kind){if(kind in kinds){return fetch(`/v2/${kind}`,{method:'POST'});}}"), document, document)
	if len(got) != 1 || got[0].Method != "POST" || got[0].Raw != "https://other.invalid/v2/alpha" {
		t.Fatalf("positive guard: %+v", got)
	}
}

func TestFiniteDomainsRejectUnknownMutationAndShadowing(t *testing.T) {
	cases := []string{
		"const table=unknown();function q(p){if(!(p in table))return;fetch(`/api/${p}`)}",
		"const table={en:1};function q(p,table){if(!(p in table))return;fetch(`/api/${p}`)}",
		"const table={en:1};function q(p,fetch){if(!(p in table))return;fetch(`/api/${p}`)}",
		"const table={en:1};function q(p){if(!(p in table))return;p=unknown();fetch(`/api/${p}`)}",
		"const table={en:1};function q(p){if(!(p in table))return;fetch(`/api/${p}`)}table[unknown()]=1;",
		"const table={en:1};const alias=table;function q(p){if(!(p in table))return;fetch(`/api/${p}`)}alias.en=2;",
		"const table={en:1};function q(p){if(!(p in table))return;fetch(`/api/${p}`)}mutate(table);",
		"const table={en:1};function q(p){if(!(p in table))return;fetch(`/api/${p}`)}mutate({table});",
		"const table={en:1};function q(p){if(!(p in table))return;fetch(`/api/${p}`)}table.mutate();",
		"const table={en:1};function q(p){if(!(p in table))return;fetch(`/api/${p}`);if(unknown()){var table;}}",
		"const table={en:1};let alias;alias=table;alias.en=2;function q(p){if(!(p in table))return;fetch(`/api/${p}`)}",
		"const table={en:1};function q(p){if(!(p in table))unknown();fetch(`/api/${p}`)}",
		"const table={en:1};function q(p){if(!(p in table))return;unknown(()=>fetch(`/api/${p}`));}",
		"const table={en:1};function q(p){if(p in table){let p=unknown();fetch(`/api/${p}`)}}",
		"const table={__proto__:other};function q(p){if(!(p in table))return;fetch(`/api/${p}`)}",
	}
	document, _ := url.Parse("https://no-guess.invalid/")
	for _, src := range cases {
		if got := Extract([]byte(src), document, document); len(got) != 0 {
			t.Errorf("speculative request for %s: %+v", src, got)
		}
	}
}

func TestDynamicImportDoesNotPreventContextParsing(t *testing.T) {
	document, _ := url.Parse("https://esm.invalid/")
	got := Extract([]byte("const table={x:()=>import('./chunk.js')};function q(p){if(!(p in table))return;fetch(`/data/${p}`)}export {q};"), document, document)
	if len(got) != 1 || got[0].Raw != "https://esm.invalid/data/x" {
		t.Fatalf("ESM context lost: %+v", got)
	}
}

func TestDownloadedGuardedFixture(t *testing.T) {
	path := os.Getenv("JS_ENUM_FIXTURE")
	if path == "" {
		t.Skip("optional downloaded script")
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	document, _ := url.Parse("https://local-debug.invalid/en")
	got := Extract(src, document, document)
	if len(got) == 0 {
		code := api.Transform(string(src), api.TransformOptions{Loader: api.LoaderJS, Format: api.FormatCommonJS, Target: api.ES2017, Supported: map[string]bool{"dynamic-import": false}})
		program, err := parser.ParseFile(nil, "", code.Code, 0)
		if err != nil {
			t.Fatal(err)
		}
		scan := enumScan{scopes: map[ast.Node]*enumScope{}}
		scan.block(program.Body, &enumScope{names: map[string]*enumCell{}}, nil, program)
		t.Logf("nodes=%d exhausted=%v functions=%d", scan.nodes, scan.exhausted, len(scan.functions))
		for _, f := range scan.functions {
			for _, stmt := range f.body.List {
				if n, ok := stmt.(*ast.IfStatement); ok {
					if u, ok := n.Test.(*ast.UnaryExpression); ok {
						if b, ok := u.Operand.(*ast.BinaryExpression); ok {
							if id, ok := b.Right.(*ast.Identifier); ok {
								if c := f.scope.get(id.Name.String()); c != nil && c.v.kind == "object" {
									t.Logf("guard table=%s dirty=%v keys=%d", id.Name.String(), c.dirty, len(c.v.obj))
								}
							}
						}
					}
				}
			}
		}
	}
	count := 0
	for _, r := range got {
		if r.Source == "js-context:enum-request" {
			count++
			t.Log(r.Method, r.Raw)
		}
	}
	if count != 2 {
		t.Fatalf("expected exactly two locale keys from actual configuration, got %d", count)
	}
}
