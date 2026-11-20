package jsast

import (
	"testing"

	"github.com/winezer0/basecrawler/internal/jsext/goja"
	"github.com/winezer0/basecrawler/internal/jsext/treesitter"
)

func TestJSONBodyEncodingSurvivesAdapter(t *testing.T) {
	for _, engine := range []Engine{{Name: "goja", Parse: goja.Extract}, {Name: "treesitter", Parse: treesitter.Extract}} {
		t.Run(engine.Name, func(t *testing.T) {
			for _, tc := range []struct {
				src  string
				json bool
			}{
				{`api.post('/api/item',{name:'x'});`, true},
				{`api.patch('/api/item',{enabled:true});`, true},
				{`fetch('/api/item',{method:'POST',body:JSON.stringify({name:'x'})});`, true},
				{`$.post('/api/item',{name:'x'});`, false},
				{`fetch('/api/item',{method:'POST',body:new FormData()});`, false},
			} {
				reqs, ok := Adapt([]Engine{engine})(tc.src)
				if !ok {
					t.Fatal(tc.src)
				}
				found := false
				for _, r := range reqs {
					if r.Raw == "/api/item" {
						found = true
						if (len(r.JSONBodyParams) > 0) != tc.json {
							t.Errorf("encoding lost for %s: %+v", tc.src, r)
						}
					}
				}
				if !found {
					t.Errorf("missing %s", tc.src)
				}
			}
		})
	}
}

func TestAutoUnionsSuccessfulEngines(t *testing.T) {
	src := `const endpoint=` + "`/${node.dataset.apiRoot}/${node.dataset.apiName}`" + `;fetch(endpoint);jsx("button",{"data-api-root":"api","data-api-name":"catalog"})`
	requests, ok := Auto(src)
	if !ok {
		t.Fatal("expected at least one parser to accept the source")
	}
	for _, request := range requests {
		if request.Raw == "/api/catalog" {
			return
		}
	}
	t.Fatalf("tree-sitter finding was hidden by an earlier successful parse: %+v", requests)
}
