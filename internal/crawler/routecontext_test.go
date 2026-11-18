package crawler

import (
	"github.com/winezer0/basecrawler/base"
	"net/url"
	"testing"
)

func TestDataContextRequiresUnambiguousPageEvidence(t *testing.T) {
	for _, tc := range []struct {
		paths []string
		want  int
	}{
		{[]string{"/tutorials/first-app"}, 2},
		{[]string{"/other/first-app"}, 1},
		{[]string{"/tutorials/first-app", "/tutorials/second-app"}, 1},
	} {
		opts := DefaultOptions()
		c, err := New(opts)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range tc.paths {
			u, _ := url.Parse("https://example.test" + path)
			c.routeContexts = append(c.routeContexts, u)
		}
		resource, _ := url.Parse("https://example.test/main.js")
		rows := c.expandDataContext([]base.Request{{Raw: "/assets/tutorials/EXPR/metadata.json", Method: "GET", Confidence: "template"}}, resource, "")
		c.Close()
		if len(rows) != tc.want {
			t.Fatalf("%v: %+v", tc.paths, rows)
		}
		if len(rows) == 2 && rows[1].Raw != "https://example.test/assets/tutorials/first-app/metadata.json" {
			t.Fatalf("wrong context: %+v", rows)
		}
	}
}
