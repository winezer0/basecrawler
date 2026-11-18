package jsext_test

import (
	"github.com/winezer0/basecrawler/internal/jsext"
	"github.com/winezer0/basecrawler/internal/jsext/goja"
	"github.com/winezer0/basecrawler/internal/jsext/treesitter"
	"testing"
)

func TestTwoSegmentAPIConstant(t *testing.T) {
	for name, fn := range map[string]jsext.Engine{"goja": goja.Extract, "treesitter": treesitter.Extract} {
		rows, err := fn([]byte(`const endpoint="/api/show-consent-banner"; const prefix="/api/v3"; useData(endpoint);`))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, r := range rows {
			if r.URL == "/api/show-consent-banner" {
				found = true
			}
			if r.URL == "/api/v3" {
				t.Fatalf("%s emitted version prefix", name)
			}
		}
		if !found {
			t.Fatalf("%s lost API constant: %+v", name, rows)
		}
	}
}
