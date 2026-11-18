package parse

import (
	"github.com/winezer0/basecrawler/base"
	"golang.org/x/net/html"
	"net/url"
	"strings"
	"testing"
)

func TestNextDataRequestsObservedRoutes(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<script id="__NEXT_DATA__" type="application/json">{"buildId":"build123","page":"/[[...slug]]","gsp":true}</script>`))
	current, _ := url.Parse("https://example.test/")
	links := []base.Request{{Raw: "/learn/setup", Source: "a"}, {Raw: "https://outside.test/x", Source: "a"}, {Raw: "/hidden", Source: "js"}, {Raw: "/style.css", Source: "a"}}
	rows := NextDataRequests(doc, links, current)
	if len(rows) != 2 || rows[0].Raw != "/_next/data/build123/index.json" || rows[1].Raw != "/_next/data/build123/learn/setup.json?slug=learn&slug=setup" {
		t.Fatalf("unexpected requests: %+v", rows)
	}
	for _, raw := range []string{`{"buildId":"build123","page":"/"}`, `{"buildId":"../bad","page":"/","gsp":true}`, `{"buildId":"build123","page":"/","gsp":true,"locale":"en"}`} {
		d, _ := html.Parse(strings.NewReader(`<script id="__NEXT_DATA__">` + raw + `</script>`))
		if got := NextDataRequests(d, links, current); len(got) != 0 {
			t.Fatalf("unjustified requests: %+v", got)
		}
	}
}

func TestNextDataRouteMatch(t *testing.T) {
	for _, tc := range []struct {
		route, path, query string
		ok                 bool
	}{
		{"/posts/[id]", "/posts/10", "id=10", true},
		{"/posts/[id]", "/posts/10/edit", "", false},
		{"/[...slug]", "/", "", false},
		{"/about", "/other", "", false},
		{"/", "/", "", true},
	} {
		q, ok := nextRouteQuery(tc.route, tc.path)
		if ok != tc.ok || (ok && q.Encode() != tc.query) {
			t.Errorf("%+v: %v %v", tc, q, ok)
		}
	}
}
