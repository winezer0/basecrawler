package parse

import (
	"strings"
	"testing"

	"github.com/dop251/goja"
)

func TestWebpackNamedFilenameFallback(t *testing.T) {
	for _, fn := range []string{
		`e=>(({11:"page-Reports"}[e]||e)+"."+{11:"aabb",12:"ccdd"}[e]+".js")`,
		`(e)=>{return ({11:"page-Reports"}[e]||e)+"."+{11:"aabb",12:"ccdd"}[e]+".js";}`,
		`function(e){return ({11:"page-Reports"}[e]||e)+"."+{11:"aabb",12:"ccdd"}[e]+".js";}`,
	} {
		got := parseBundle([]byte(`r.p="/assets/";r.u=` + fn))
		paths := map[string]bool{}
		for _, c := range got.Chunks {
			paths[c.Path] = true
		}
		if !paths["/assets/page-Reports.aabb.js"] || !paths["/assets/12.ccdd.js"] || len(paths) != 2 {
			t.Errorf("filename semantics lost for %s: %+v", fn, got.Chunks)
		}
	}
}

func TestWebpackFilenameRejectsUnknownOrMismatchedExpressions(t *testing.T) {
	for _, fn := range []string{
		`e=>unknown(e)+"."+{11:"aabb"}[e]+".js"`,
		`e=>({11:"page-Reports"}[other]||e)+"."+{11:"aabb"}[e]+".js"`,
		`e=>({11:"page-Reports"}[e]||other)+"."+{11:"aabb"}[e]+".js"`,
		`e=>e+e+"."+{11:"aabb"}[e]+".js"`,
	} {
		if got := parseBundle([]byte(`r.u=` + fn)); len(got.Chunks) != 0 {
			t.Errorf("unknown expression produced guessed chunks: %+v", got.Chunks)
		}
	}
}

func TestWebpackFilenameNumericPropertyKeys(t *testing.T) {
	got := parseBundle([]byte(`r.u=n=>({5e3:"page-Reports"}[n]||n)+"."+{5e3:"aabb",0x10:"ccdd"}[n]+".js"`))
	paths := map[string]bool{}
	for _, c := range got.Chunks {
		paths[c.Path] = true
	}
	if !paths["page-Reports.aabb.js"] || !paths["16.ccdd.js"] || len(paths) != 2 {
		t.Fatalf("numeric property keys changed JS semantics: %+v", got.Chunks)
	}
}

func TestWebpackParenthesizedLookupMatchesJavaScript(t *testing.T) {
	for _, fn := range []string{
		`n=>"chunk-"+n+"."+({11:"aabb",12:"ccdd"})[n]+".js"`,
		`n=>"chunk-"+n+"."+((({11:"aabb",12:"ccdd"})))[n]+".js"`,
		`function(n){return ("chunk-"+n+"."+({11:"aabb",12:"ccdd"})[n]+".js");}`,
		`n=>((({11:"pretty"}))[n]||n)+"."+({11:"aabb",12:"ccdd"})[n]+".js"`,
		`n=>"chunk-"+n+"."+({5e3:"aabb",0x10:"ccdd"})[n]+".js"`,
	} {
		t.Run(fn, func(t *testing.T) {
			got := parseBundle([]byte(`r.p="/assets/";r.u=` + fn))
			if len(got.Chunks) != 2 {
				t.Fatalf("chunks=%+v", got.Chunks)
			}
			vm := goja.New()
			for _, chunk := range got.Chunks {
				value, err := vm.RunString(`(` + fn + `)(` + chunk.ID + `)`)
				if err != nil || chunk.Path != "/assets/"+value.String() || chunk.Source != "webpack.u" {
					t.Fatalf("chunk=%+v JS=%v err=%v", chunk, value, err)
				}
			}
		})
	}
}

func TestWebpackParenthesizedLookupDoesNotGuess(t *testing.T) {
	for _, fn := range []string{
		`n=>"chunk-"+n+"."+({11:"aabb"})[other]+".js"`,
		`n=>"chunk-"+n+"."+({11:"aabb"},unknown)[n]+".js"`,
		`n=>"chunk-"+n+"."+({11:unknown})[n]+".js"`,
		`n=>"chunk-"+n+"."+({11:"aabb",11:"ccdd"})[n]+".js"`,
		`n=>"chunk-"+n+"."+({[11]:"aabb"})[n]+".js"`,
		`n=>"chunk-"+n+"."+({...other,11:"aabb"})[n]+".js"`,
		`n=>"chunk-"+n+"."+({11:"aabb"})[n]()+".js"`,
		`n=>"chunk-"+n+"."+({__proto__:"aabb"})[n]+".js"`,
		`n=>"chunk-"+n+"."+({11:"aabb"})[n=11]+".js"`,
		`n=>"chunk-"+n+"."+` + strings.Repeat("(", 40) + `{11:"aabb"}` + strings.Repeat(")", 40) + `[n]+".js"`,
	} {
		t.Run(fn, func(t *testing.T) {
			if got := parseBundle([]byte(`r.p="/assets/";r.u=` + fn)); len(got.Chunks) != 0 {
				t.Fatalf("unsupported expression produced requests: %+v", got.Chunks)
			}
		})
	}
}
