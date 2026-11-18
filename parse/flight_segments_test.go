package parse

import (
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/winezer0/basecrawler/base"
)

func TestDownloadedFlightTree(t *testing.T) {
	path := os.Getenv("FLIGHT_TREE_FIXTURE")
	if path == "" {
		t.Skip("optional saved real Flight response")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	routes := NextFlightRoutes(body)
	if len(routes) == 0 {
		t.Fatal("real server tree was not decoded")
	}
	for _, route := range routes {
		if !strings.HasSuffix(route.Segment, "/__PAGE__") {
			t.Fatalf("incomplete segment: %+v", route)
		}
	}
	t.Logf("decoded %d observed server route patterns", len(routes))
}

func TestFlightTreeGeneratesOnlyObservedMatchingSegments(t *testing.T) {
	for _, prefix := range []string{"docs", "unrelated"} {
		body := []byte(`:HL["/styles.css","style"]
3:[["children",{"s":"__PAGE__"}]]
2:[["children",{"s":{"n":"slug","t":"oc"},"c":"$Q3"}]]
1:[["children",{"s":"` + prefix + `","c":"$Q2"}]]
0:{"t":{"t":{"s":"(layout)","c":"$Q1"}}}
`)
		routes := NextFlightRoutes(body)
		if len(routes) != 1 || routes[0].Segment != "/!KGxheW91dCk/"+prefix+"/$oc$slug/__PAGE__" {
			t.Fatalf("%+v", routes)
		}
		observed := []base.Request{
			{Raw: "https://renamed.test/" + prefix + "/child?x=1&_rsc=old", Kind: "rsc", Headers: map[string]string{"Rsc": "1", "Next-Router-Prefetch": "1", "Next-Router-Segment-Prefetch": "/_tree", "Next-Url": "/home"}},
			{Raw: "https://renamed.test/other?_rsc=old", Kind: "rsc", Headers: map[string]string{"Rsc": "1", "Next-Router-Segment-Prefetch": "/_tree"}},
			{Raw: "https://renamed.test/" + prefix + "/unguarded"},
		}
		got := NextFlightSegmentRequests(routes, observed)
		if len(got) != 1 || got[0].Headers["Next-Router-Segment-Prefetch"] != routes[0].Segment {
			t.Fatalf("%+v", got)
		}
		u, _ := url.Parse(got[0].Raw)
		if u.Query().Get("x") != "1" || len(u.Query().Get("_rsc")) != 16 || u.Query().Get("_rsc") == "old" {
			t.Fatal(u)
		}
	}
}

func TestFlightTreeRejectsCyclesAndIncompleteModels(t *testing.T) {
	for _, body := range []string{`0:{"t":"$0"}`, `0:{"s":"docs","c":"$Q1"}` + "\n" + `1:[["children","$0"]]`, `0:{"s":{"n":"slug","t":"unknown"},"c":[]}`} {
		if got := NextFlightRoutes([]byte(body)); len(got) != 0 {
			t.Fatalf("%s: %+v", body, got)
		}
	}
	if strings.Contains(encodeFlightSegment("(group)"), "=") {
		t.Fatal("base64 padding in segment")
	}
	if !(FlightRoute{Parts: []FlightRoutePart{{Value: "docs"}, {Dynamic: "d"}}}).matches("/docs/one") || (FlightRoute{Parts: []FlightRoutePart{{Value: "docs"}, {Dynamic: "d"}}}).matches("/docs/one/two") {
		t.Fatal("dynamic segment cardinality")
	}
}
