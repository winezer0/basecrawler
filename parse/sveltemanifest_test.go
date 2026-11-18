package parse

import (
	"net/url"
	"strings"
	"testing"
)

const manifestFixture = "const s=[0,2,3], c={\"/docs/[topic]\":[-16],\"/(authed)/playground\":[7,[2]],\"/(authed)/playground/[...id]\":[~8,[2]],\"/docs/[topic]/[...path]\":[-17,[3]],\"/plain\":[5]};export{s as server_loads,c as dictionary};"

func TestSvelteManifestDataContracts(t *testing.T) {
	m := ParseSvelteManifest([]byte(manifestFixture))
	if m == nil {
		t.Fatal("no manifest")
	}
	origin, _ := url.Parse("https://example.test/_app/immutable/entry/app.js")
	var pages []*url.URL
	for _, p := range []string{"/docs/svelte", "/docs/kit/introduction", "/playground/hello-world?show=input"} {
		u, _ := url.Parse("https://example.test" + p)
		pages = append(pages, u)
	}
	got := map[string]bool{}
	for _, r := range m.Requests(origin, pages) {
		got[r.Raw] = true
	}
	for _, p := range []string{"/docs/svelte/__data.json?x-sveltekit-invalidated=01", "/playground/__data.json?x-sveltekit-invalidated=010", "/docs/kit/introduction/__data.json?x-sveltekit-invalidated=011", "/playground/hello-world/__data.json?show=input&x-sveltekit-invalidated=011"} {
		if !got["https://example.test"+p] {
			t.Errorf("missing %s: %v", p, got)
		}
	}
	for u := range got {
		if strings.Contains(u, "[topic]") || strings.Contains(u, "(authed)") {
			t.Fatalf("sent manifest pattern %s", u)
		}
	}
}

func TestSvelteManifestRequiresExplicitExports(t *testing.T) {
	for _, src := range []string{`const dictionary={"/x":[~5]};const server_loads=[0];`, `export const dictionary=fn();export const server_loads=[0];`, `export const dictionary={"/x":[~5]};export const server_loads=unknown;`, `const c={"/x":[~5]};const s=[0];c=unknown;export{c as dictionary,s as server_loads};`} {
		if ParseSvelteManifest([]byte(src)) != nil {
			t.Errorf("accepted unresolved manifest %s", src)
		}
	}
	if ParseSvelteManifest([]byte(`export const dictionary={"/x":[~5,[,2],[,1]]};export const server_loads=[0,2];`)) == nil {
		t.Fatal("sparse layout manifest rejected")
	}
}
