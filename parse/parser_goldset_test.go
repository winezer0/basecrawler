package parse_test

import (
	"fmt"
	"sort"
	"testing"

	"github.com/winezer0/basecrawler/parse"
	"github.com/winezer0/basecrawler/parse/ast"
)

type parserGoldCase struct {
	name           string
	parse          func() []parse.Request
	want           []string
	params         map[string][]string
	jsonBodyParams map[string][]string
}

func TestParserGoldset(t *testing.T) {
	astOptions := parse.Options{JSMode: parse.JSModeAST, JSExtract: ast.Auto}
	cases := []parserGoldCase{
		{
			name: "static-html-links-and-form-contract",
			parse: func() []parse.Request {
				reqs, err := parse.ParseHTML([]byte(`<a href="/docs/start">Start</a><form action="/api/search" method="post"><input name="term"></form>`), parse.DefaultOptions())
				if err != nil {
					t.Fatal(err)
				}
				return reqs
			},
			want:   []string{"GET /docs/start", "POST /api/search"},
			params: map[string][]string{"POST /api/search": {"term"}},
		},
		{
			name: "javascript-methods-and-static-prefix",
			parse: func() []parse.Request {
				return parse.ParseJS([]byte(`fetch("/api/users?page=1"); axios.post("/api/orders", {id: 1}); const API="/api/v2"; fetch(API+"/health");`), astOptions)
			},
			want:   []string{"GET /api/users?page=1", "POST /api/orders", "GET /api/v2/health"},
			params: map[string][]string{"POST /api/orders": {"id"}},
		},
		{
			name: "css-import-and-url",
			parse: func() []parse.Request {
				return parse.ParseCSS([]byte(`@import url("/css/base.css"); .hero{background:url('/img/hero.svg')}`))
			},
			want: []string{"GET /css/base.css", "GET /img/hero.svg"},
		},
		{
			name: "json-hrefs",
			parse: func() []parse.Request {
				return parse.ParseJSON([]byte(`{"next":"/api/list?page=2","self":"/docs/item","opaque":"not a URL"}`))
			},
			want: []string{"GET /api/list?page=2", "GET /docs/item"},
		},
		{
			name: "indexed-source-map-content",
			parse: func() []parse.Request {
				body := []byte(`{"version":3,"sections":[{"offset":{"line":0,"column":0},"map":{"version":3,"sources":["users.ts"],"sourcesContent":["fetch('/api/users')"]}},{"offset":{"line":1,"column":0},"map":{"version":3,"sources":["orders.ts"],"sourcesContent":["axios.post('/api/orders',{id:1})"]}}]}`)
				return parse.ParseSourceMap(body)
			},
			want:           []string{"GET /api/users", "POST /api/orders"},
			jsonBodyParams: map[string][]string{"POST /api/orders": {"id"}},
		},
		{
			name: "openapi-methods",
			parse: func() []parse.Request {
				return parse.ParseOpenAPI([]byte(`{"openapi":"3.0.0","paths":{"/api/orders":{"get":{"parameters":[{"name":"page","in":"query"}]},"post":{"parameters":[{"name":"id","in":"path"}]}}}}`))
			},
			want: []string{"GET /api/orders", "POST /api/orders"},
		},
		{
			name: "nuxt-hydration-json",
			parse: func() []parse.Request {
				return parse.ParseInlineJSON(`{"page":"/docs/guide","api":"/api/items"}`, "nuxt-data")
			},
			want: []string{"GET /docs/guide", "GET /api/items"},
		},
	}

	var totalTP, totalFP, totalFN int
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.parse()
			actual := make(map[string]parse.Request)
			for _, req := range got {
				method := req.Method
				if method == "" {
					method = "GET"
				}
				actual[method+" "+req.Raw] = req
			}
			expected := make(map[string]bool, len(tc.want))
			for _, key := range tc.want {
				expected[key] = true
			}
			for key, req := range actual {
				if !expected[key] {
					t.Errorf("unexpected candidate %q from %s", key, req.Source)
					totalFP++
					continue
				}
				totalTP++
				if wantParams, ok := tc.params[key]; ok {
					gotParams := append([]string(nil), req.Params...)
					sort.Strings(gotParams)
					sort.Strings(wantParams)
					if fmt.Sprint(gotParams) != fmt.Sprint(wantParams) {
						t.Errorf("%q parameters = %v, want %v", key, gotParams, wantParams)
					}
				}
				if wantParams, ok := tc.jsonBodyParams[key]; ok {
					gotParams := append([]string(nil), req.JSONBodyParams...)
					sort.Strings(gotParams)
					sort.Strings(wantParams)
					if fmt.Sprint(gotParams) != fmt.Sprint(wantParams) {
						t.Errorf("%q JSON body parameters = %v, want %v", key, gotParams, wantParams)
					}
				}
			}
			for key := range expected {
				if _, ok := actual[key]; !ok {
					t.Errorf("missing candidate %q", key)
					totalFN++
				}
			}
		})
	}
	precisionDenominator, recallDenominator := totalTP+totalFP, totalTP+totalFN
	precision, recall := 0.0, 0.0
	if precisionDenominator > 0 {
		precision = float64(totalTP) / float64(precisionDenominator)
	}
	if recallDenominator > 0 {
		recall = float64(totalTP) / float64(recallDenominator)
	}
	t.Logf("parser goldset: TP=%d FP=%d FN=%d precision=%.3f recall=%.3f", totalTP, totalFP, totalFN, precision, recall)
}
