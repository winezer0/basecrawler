package parse

import "testing"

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
