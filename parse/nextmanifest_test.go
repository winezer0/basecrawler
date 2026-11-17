package parse

import "testing"

func TestNextBuildManifestRoutes(t *testing.T) {
	src := `self.__BUILD_MANIFEST = {
	  sortedPages: ["/", "/about", "/users/[id]", "/docs/[[...slug]]", "/_app", "/_error"],
	  pages: {"/about": ["static/chunks/pages/about.js"]}
	};`
	if !LooksLikeBundle([]byte(src)) {
		t.Fatal("Next.js build manifest was not recognized as a bundle")
	}

	got := ParseBundle([]byte(src), Options{ChunkRecover: true})
	want := []string{"/", "/about", "/users/:id", "/docs/:slug"}
	if len(got.Routes) != len(want) {
		t.Fatalf("got routes %+v, want %d routes", got.Routes, len(want))
	}
	for i, path := range want {
		if got.Routes[i].Path != path || got.Routes[i].Source != "next-build-manifest" {
			t.Errorf("route %d = %+v, want %q from next-build-manifest", i, got.Routes[i], path)
		}
	}
}

func TestNextBuildManifestDoesNotTreatChunkMapAsRoutes(t *testing.T) {
	src := `self.__BUILD_MANIFEST = {sortedPages:["/", "/about"], pages:{"/about":["/_next/static/chunks/pages/about.js"]}};`
	got := ParseBundle([]byte(src), Options{ChunkRecover: true})
	for _, route := range got.Routes {
		if route.Path == "/_next/static/chunks/pages/about.js" {
			t.Fatalf("build asset leaked into route list: %+v", got.Routes)
		}
	}
}

func TestNextBuildManifestMarkerRequired(t *testing.T) {
	src := `const manifest = {sortedPages:["/about"]};`
	got := ParseBundle([]byte(src), Options{ChunkRecover: true})
	if len(got.Routes) != 0 {
		t.Fatalf("unrelated sortedPages object produced routes: %+v", got.Routes)
	}
}
