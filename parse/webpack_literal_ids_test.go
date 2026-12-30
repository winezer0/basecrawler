package parse

import (
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func literalChunkPaths(src string) []string {
	var paths []string
	for _, chunk := range parseBundle([]byte(src)).Chunks {
		if chunk.Source == "webpack.literal-id" {
			paths = append(paths, chunk.Path)
		}
	}
	sort.Strings(paths)
	return paths
}

func TestWebpackLiteralChunkIDs(t *testing.T) {
	for _, test := range []struct {
		name, source string
		paths        []string
	}{
		{"named", `var r={};r.p="/assets/";r.u=e=>"chunks/"+e+".js";r.e=function(id){return r.p+r.u(id)};r.e("catalog");r.e("profile");`, []string{"/assets/chunks/catalog.js", "/assets/chunks/profile.js"}},
		{"numeric", `var r={};r.p="/assets/";r.u=function(n){return "chunks/"+n+".js"};r.e=n=>r.p+r.u(n);r.e(0x10);r.e(5e3);`, []string{"/assets/chunks/16.js", "/assets/chunks/5000.js"}},
		{"closures", `(()=>{function r(){};(()=>{r.p="/assets/";r.u=x=>"chunks/"+x+".js";r.e=x=>r.p+r.u(x);})();function lazy(){r.e("catalog")}lazy()})();`, []string{"/assets/chunks/catalog.js"}},
		{"shadowed-call", `var r={};r.p="/assets/";r.u=e=>e+".js";r.e=x=>r.p+r.u(x);function other(r){r.e("wrong")}r.e("catalog");`, []string{"/assets/catalog.js"}},
		{"two-runtimes", `var a={},b={};a.p="/one/";a.u=e=>e+".js";a.e=x=>a.p+a.u(x);b.p="/two/";b.u=e=>e+".js";b.e=x=>b.p+b.u(x);a.e("left");b.e("right");`, []string{"/one/left.js", "/two/right.js"}},
		{"whitespace", "var r={};r.p=\"/a/\";r.u=x=>x+\".js\";r.e=x=>r.p+r.u(x);r.e /* literal */ (\"catalog\");", []string{"/a/catalog.js"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := literalChunkPaths(test.source); !reflect.DeepEqual(got, test.paths) {
				t.Fatalf("got %v want %v", got, test.paths)
			}
		})
	}
}

func TestWebpackLiteralChunkRejectsUnprovenContracts(t *testing.T) {
	base := `var r={};r.p="/assets/";r.u=e=>"chunks/"+e+".js";r.e=x=>r.p+r.u(x);`
	for _, source := range []string{
		base + `r.e(unknown);`, base + `r.e("../private");`, base + `r.e("https://other/evil");`,
		base + `function f(r){r.e("shadowed")}`, base + `// r.e("comment")`,
		base + `const text="r.e('string-only')";`, base + `r.u=x=>x+".js";r.e("wrong");`,
		base + `r.p="/other/";r.e("wrong");`, base + `r={};r.e("wrong");`,
		base + `r[key]=other;r.e("wrong");`, base + `var alias=r;alias.u=other;r.e("wrong");`,
		base + `Object.assign(r,{p:"/wrong/"});r.e("wrong");`, base + `delete r.p;r.e("wrong");`,
		`var a={},b={};a.p="/a/";a.u=x=>x+".js";a.e=x=>a.p+a.u(x);b.e("wrong");`,
		`var r={};r.p="/a/";r.u=x=>unknown(x)+".js";r.e=x=>r.p+r.u(x);r.e("wrong");`,
		base + `eval("r.p=other");r.e("wrong");`, base + `r.e("wrong");function incomplete(`,
		base + `for(r in {}){}r.e("wrong");`,
		base + `var [alias]=[r];alias.p="/bad/";r.e("wrong");`,
		base + `var alias;[alias]=[r];alias.p="/bad/";r.e("wrong");`,
		base + `Reflect.set(r,"u",other);r.e("wrong");`,
		base + `Object.defineProperties(r,{u:{value:other}});r.e("wrong");`,
		`var r={};r.p="/a/";r.u=x=>x+".js";r.e=x=>x;r.e("metadata-only");`,
		`var r={};r.p="/a/";r.u=x=>x+".js";r.e=x=>{x="different";return r.p+r.u(x)};r.e("wrong");`,
		`var r={};r.p="/a/";r.u=x=>x+".js";r.e=x=>{x++;return r.p+r.u(x)};r.e(1);`,
		`var r={};r.p="/a/";r.u=x=>x+".js";r.e=function(x){arguments[0]="other";return r.p+r.u(x)};r.e("wrong");`,
		`var r={};r.p="/a/";r.u=x=>x+".js";r.f={};r.f.j=x=>r.p+r.u(x);r.e=x=>r.f.j(x+1);r.e(1);`,
		`var r={};r.p="/a/";r.u=x=>x+".js";r.f={};r.f.j=x=>r.p+r.u(x);r.f.other=x=>{};r.e=x=>r.f.other(x);r.e("wrong");`,
		`var r={};r.p="/a/";r.u=x=>x+".js";r.f={};r.f.j=x=>r.p+r.u(x);r.e=x=>r.f.j(x);r.f={};r.e("wrong");`,
		`var r={};r.p="/a/";r.u=x=>x+".js";r.f={};r.f.j=x=>r.p+r.u(x);r.e=x=>r.f.j(x);var f=r.f;f.j=other;r.e("wrong");`,
		`function r(){r.p="/changed/"}r.p="/a/";r.u=x=>x+".js";r.e=x=>r.p+r.u(x);r();r.e("wrong");`,
		`var r=function self(){self.p="/changed/"};r.p="/a/";r.u=x=>x+".js";r.e=x=>r.p+r.u(x);r();r.e("wrong");`,
	} {
		if got := literalChunkPaths(source); len(got) != 0 {
			t.Errorf("unproven source emitted %v: %s", got, source)
		}
	}
}

func TestWebpackLiteralCompiledProductionAndMinified(t *testing.T) {
	for _, file := range []string{"webpack_mapless_production.js", "webpack_mapless_minified.js"} {
		src, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		chunks := literalChunkPaths(string(src))
		if len(chunks) != 2 || !strings.HasSuffix(chunks[0], "/chunks/catalog.js") || !strings.HasSuffix(chunks[1], "/chunks/profile.js") {
			t.Fatalf("compiled webpack fixture failed for %s: %v", file, chunks)
		}
	}
}

func TestWebpackLiteralRecoveryReportsBounds(t *testing.T) {
	base := `var r={};r.p="/a/";r.u=e=>e+".js";r.e=e=>r.p+r.u(e);`
	var source strings.Builder
	source.WriteString(base)
	for i := 0; i < 257; i++ {
		fmt.Fprintf(&source, `r.e("chunk%d");`, i)
	}
	result := parseBundle([]byte(source.String()))
	if len(result.Chunks) != 256 || !result.Truncated {
		t.Fatalf("ID budget not reported: %d %v", len(result.Chunks), result.Truncated)
	}
	result = parseBundle([]byte(base + strings.Repeat("var padding=0;", 30000) + `r.e("catalog");`))
	if !result.Truncated {
		t.Fatal("AST node budget not reported")
	}
}

func TestWebpackLiteralRecoveryDoesNotJoinDecodedEvalBindings(t *testing.T) {
	source := `var r={};r.p="/a/";r.u=x=>x+".js";r.e=x=>r.p+r.u(x);function eval(){};eval("r.e('not-executed')");`
	result := ParseBundle([]byte(source), Options{ChunkRecover: true, Deobf: DeobfLight})
	for _, chunk := range result.Chunks {
		if chunk.Source == "webpack.literal-id" {
			t.Fatalf("decoded eval lost ownership: %+v", chunk)
		}
	}
}

func BenchmarkWebpackLiteralCompiled(b *testing.B) {
	source, err := os.ReadFile("testdata/webpack_mapless_minified.js")
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if len(parseBundle(source).Chunks) != 2 {
			b.Fatal("missing compiled chunks")
		}
	}
}
