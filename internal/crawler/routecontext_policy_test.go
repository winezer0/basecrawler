package crawler

import (
	"net/url"
	"reflect"
	"testing"

	"github.com/winezer0/basecrawler/base"
)

func TestObservedContextBindingIndependentOfRouteProbe(t *testing.T) {
	for _, probes := range []bool{false, true} {
		name := "probes-disabled"
		if probes {
			name = "probes-enabled"
		}
		t.Run(name, func(t *testing.T) {
			for _, tc := range []struct {
				name   string
				method string
				peers  []base.Request
				want   bool
			}{
				{name: "observed namespace", method: "GET", peers: []base.Request{{Raw: "/api/team-a/items/known", Method: "GET", Evidence: "request-call"}}, want: true},
				{name: "write interface preserves contract", method: "POST", peers: []base.Request{{Raw: "/api/team-a/items/known", Method: "GET", Evidence: "request-call"}}, want: true},
				{name: "unknown namespace", method: "GET"},
				{name: "ambiguous namespace", method: "GET", peers: []base.Request{{Raw: "/api/team-a/items/known", Method: "GET", Evidence: "request-call"}, {Raw: "/api/team-b/items/known", Method: "GET", Evidence: "request-call"}}},
				{name: "unproven literal", method: "GET", peers: []base.Request{{Raw: "/api/team-a/items/known", Method: "GET", Evidence: "expression"}}},
				{name: "foreign host", method: "GET", peers: []base.Request{{Raw: "https://other.test/api/team-a/items/known", Method: "GET", Evidence: "request-call"}}},
			} {
				t.Run(tc.name, func(t *testing.T) {
					opts := testNoProbeOptions()
					opts.RouteExpand = probes
					c, err := New(opts)
					if err != nil {
						t.Fatal(err)
					}
					defer c.Close()
					resource, _ := url.Parse("https://app.test/app.js")
					template := base.Request{Raw: "/api/EXPR/search", Method: tc.method, Confidence: "template", Evidence: "request-call", Headers: map[string]string{"Content-Type": "application/json"}, JSONBodyParams: []string{"query"}}
					input := append([]base.Request{template}, tc.peers...)
					got := c.expandDataContext(input, resource, "")
					if !tc.want {
						if !reflect.DeepEqual(got, input) {
							t.Fatalf("unproven context expanded: %+v", got)
						}
						return
					}
					if len(got) != len(input)+1 {
						t.Fatalf("observed context binding lost: %+v", got)
					}
					want := template
					want.Raw, want.Source, want.Confidence = "https://app.test/api/team-a/search", "js:request-context", ""
					if !reflect.DeepEqual(got[len(input)], want) {
						t.Fatalf("contract = %+v, want %+v", got[len(input)], want)
					}
				})
			}
		})
	}
}
