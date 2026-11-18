package parse

import (
	"net/url"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestSvelteKitDataRequests(t *testing.T) {
	for _, tc := range []struct {
		name, nodes, ids, page string
		masks                  []string
	}{
		{"server nodes", `[{type:"data",data:{nested:[{type:"skip"}]},uses:{}},{type:"data",data:{},uses:{}},null]`, "[0,2,8]", "https://example.test/playground", []string{"110", "010"}},
		{"query", `[{type:"data",data:{},uses:{}},{type:"data",data:{},uses:{}},{type:"data",data:{},uses:{params:["id"]}}]`, "[0,2,8]", "https://example.test/playground/hello-world?show=input", []string{"111", "011"}},
		{"dependent root", `[{type:"data",data:{},uses:{url:1}},{type:"data",data:{},uses:{}}]`, "[0,2]", "https://example.test/docs/", []string{"11"}},
		{"escaped slash", `[{type:"data",data:{},uses:{}}]`, "[0]", "https://example.test/docs/a%2Fb", []string{"1"}},
		{"no server", `[null,null]`, "[0,2]", "https://example.test/", nil},
		{"mismatch", `[{type:"data",data:{},uses:{}}]`, "[0,2]", "https://example.test/", nil},
		{"unknown", `[someFunction()]`, "[0]", "https://example.test/", nil},
		{"reserved query", `[{type:"data",data:{},uses:{}}]`, "[0]", "https://example.test/?x-sveltekit-invalidated=1", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `<script>__sveltekit_example={};kit.start(app,element,{node_ids:` + tc.ids + `,data:` + tc.nodes + `,form:null,error:null});</script>`
			doc, err := html.Parse(strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			page, _ := url.Parse(tc.page)
			var masks []string
			for _, r := range SvelteKitDataRequests(doc, page) {
				u, err := url.Parse(r.Raw)
				if err != nil {
					t.Fatal(err)
				}
				masks = append(masks, u.Query().Get("x-sveltekit-invalidated"))
				if u.EscapedPath() != strings.TrimSuffix(page.EscapedPath(), "/")+"/__data.json" || u.Query().Get("show") != page.Query().Get("show") || r.Source != "svelte-data:hydration" {
					t.Fatalf("invalid endpoint %+v", r)
				}
				if strings.HasSuffix(page.Path, "/") && u.Query().Get("x-sveltekit-trailing-slash") != "1" {
					t.Fatal("lost trailing slash semantics")
				}
			}
			if !reflect.DeepEqual(masks, tc.masks) {
				t.Fatalf("masks=%v want=%v", masks, tc.masks)
			}
		})
	}
}

func TestSvelteHydrationIgnoresTextAndRejectsTruncation(t *testing.T) {
	for _, src := range []string{
		`const text='kit.start(a,b,{node_ids:[0],data:[{type:"data"}]})';`,
		`kit.start(a,b,{node_ids:[0],data:[{type:"data"}]`,
		`kit.start(a,b,{node_ids:[0],data:[{type:"skip"}]});`,
	} {
		if got := svelteHydrationMasks([]byte(src)); len(got) != 0 {
			t.Fatalf("false hydration %q: %v", src, got)
		}
	}
}
