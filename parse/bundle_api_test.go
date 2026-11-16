package parse

import (
	"testing"
)

func TestParseBundleAppliesPreprocessingAndDeobfuscation(t *testing.T) {
	const recovered = `const __vite__mapDeps=(i,m=__vite__mapDeps,d=(m.f||(m.f=["assets/Lazy.a1b2c3.js"])))=>i.map(i=>d[i]);`
	preprocessed := ParseBundle([]byte("unrecognized input"), Options{
		ChunkRecover: true,
		JSPreprocess: func(string) string { return recovered },
	})
	if len(preprocessed.Chunks) != 1 || preprocessed.Chunks[0].Path != "/assets/Lazy.a1b2c3.js" {
		t.Fatalf("preprocessed bundle was not recovered: %+v", preprocessed)
	}

	deobfuscated := ParseBundle([]byte(`eval("import('./lazy.js')")`), Options{
		ChunkRecover: true,
		Deobf:        DeobfLight,
	})
	if len(deobfuscated.Chunks) != 1 || deobfuscated.Chunks[0].Path != "./lazy.js" {
		t.Fatalf("deobfuscated ESM chunk was not recovered: %+v", deobfuscated)
	}
}

func TestLooksLikeBundleRecognizesESMDynamicImport(t *testing.T) {
	if !LooksLikeBundle([]byte(`import("./lazy.js")`)) {
		t.Fatal("ESM dynamic import should pass the bundle recovery gate")
	}
}
