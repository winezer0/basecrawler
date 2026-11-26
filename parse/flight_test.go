package parse

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/winezer0/basecrawler/base"
	"golang.org/x/net/html"
)

func TestFlightPrefetchRequiresEvidence(t *testing.T) {
	u, _ := url.Parse("https://example.test/docs")
	links := []base.Request{{Raw: "/learn?x=1", Source: "a"}, {Raw: "https://other.test/learn", Source: "a"}, {Raw: "/docs#part", Source: "a"}, {Raw: "/api", Source: "js"}}
	doc, _ := html.Parse(strings.NewReader(`<script>self.__next_f.push([0]);</script>`))
	got := NextFlightRequests(doc, links, u, http.Header{"Vary": []string{"RSC, Next-Router-Segment-Prefetch"}})
	if len(got) != 1 || got[0].Headers["Rsc"] != "1" || got[0].Headers["Next-Router-Segment-Prefetch"] != "/_tree" {
		t.Fatalf("%+v", got)
	}
	target, _ := url.Parse(got[0].Raw)
	if target.Query().Get("x") != "1" || len(target.Query().Get("_rsc")) != 16 {
		t.Fatal(target)
	}
	ordinary, _ := html.Parse(strings.NewReader(`<script>var text="__next_f";</script>`))
	if len(NextFlightRequests(ordinary, links, u, nil)) != 0 {
		t.Fatal("ordinary HTML generated protocol requests")
	}
	if len(NextFlightRequests(doc, links, target, nil)) != 0 {
		t.Fatal("recursive RSC prefetch")
	}
}

func TestFlightRecordsAndLengthPrefixedText(t *testing.T) {
	// The fake model is embedded in the text record, not a Flight record.
	text := "\n3:{\"href\":\"/fake\"}\n"
	body := []byte("0:{\"href\":\"/real\"}\n1:I[\"mod\",[\"/_next/static/chunk.js\"]]\n2:T" + strconv.FormatInt(int64(len(text)), 16) + "," + text + "4:{\"href\":\"/last\"}\n")
	got := ParseFlight(body)
	seen := map[string]bool{}
	for _, r := range got {
		seen[r.Raw] = true
	}
	if !seen["/real"] || !seen["/last"] || !seen["/_next/static/chunk.js"] || seen["/fake"] {
		t.Fatalf("%+v", got)
	}
}

func TestFlightSourceFilenamesAndRouteTemplatesAreCluesUnlessExplicitURLFields(t *testing.T) {
	body := []byte(`0:{"filename":"/app/page.tsx","source":"/app/lib/data.ts","route":"/blog/[slug]","href":"/linked/page.tsx","url":"/api/live","payload":"/api/from-payload"}`)
	got := ParseFlight(body)
	byURL := make(map[string]base.Request, len(got))
	for _, request := range got {
		byURL[request.Raw] = request
	}
	for _, raw := range []string{"/app/page.tsx", "/app/lib/data.ts"} {
		request, ok := byURL[raw]
		if !ok || request.Confidence != "clue" || request.Evidence != "source-file-metadata" {
			t.Errorf("source-file field should remain a clue: %q got %+v", raw, request)
		}
	}
	route, ok := byURL["/blog/[slug]"]
	if !ok || route.Confidence != "clue" || route.Evidence != "route-template-metadata" {
		t.Errorf("RSC route template should remain a clue: got %+v", route)
	}
	for _, raw := range []string{"/linked/page.tsx", "/api/live", "/api/from-payload"} {
		request, ok := byURL[raw]
		if !ok || request.Confidence != "" {
			t.Errorf("URL field or ordinary payload URL should remain fetchable: %q got %+v", raw, request)
		}
		if (raw == "/linked/page.tsx" || raw == "/api/live") && request.Evidence != "explicit-url-field" {
			t.Errorf("explicit URL field should retain its source evidence: %q got %+v", raw, request)
		}
	}
}

func TestFlightBinaryPayloadCannotForgeModelRecords(t *testing.T) {
	for _, tag := range "AOobUSsLlGgMmV" {
		payload := "\n3:{\"href\":\"/fake\"}\n"
		body := []byte("1:" + string(tag) + strconv.FormatInt(int64(len(payload)), 16) + "," + payload + "4:{\"href\":\"/real\"}\n")
		got := ParseFlight(body)
		if len(got) != 1 || got[0].Raw != "/real" {
			t.Fatalf("binary tag %c: %+v", tag, got)
		}
	}
}

func TestAnonymousFlightHintsDoNotHideLaterModels(t *testing.T) {
	got := ParseFlight([]byte(":HL[\"/styles.css\",\"style\"]\n0:{\"href\":\"/real\"}\n"))
	if len(got) != 1 || got[0].Raw != "/real" {
		t.Fatalf("anonymous hint stopped parsing: %+v", got)
	}
}

func TestFlightExplicitURLFieldsDoNotInstantiateDynamicRoutes(t *testing.T) {
	for _, field := range []string{"href", "url", "action", "src"} {
		for _, path := range []string{"/blog/[slug]", "/docs/[...parts]", "/docs/[[...parts]]"} {
			body := []byte(`0:{"` + field + `":"` + path + `"}`)
			got := ParseFlight(body)
			if len(got) != 1 || got[0].Confidence != "clue" || got[0].Evidence != "route-template-metadata" {
				t.Errorf("%s=%s should remain an unresolved template: %+v", field, path, got)
			}
		}
	}
	got := ParseFlight([]byte(`0:{"href":"/blog/real-slug?view=full","src":"/assets/photo.png"}`))
	if len(got) != 2 {
		t.Fatalf("lost concrete URLs: %+v", got)
	}
	for _, request := range got {
		if request.Confidence != "" || request.Evidence != "explicit-url-field" {
			t.Errorf("concrete URL should remain fetchable: %+v", request)
		}
	}
}

func TestFlightFormActionRetainsSiblingMethod(t *testing.T) {
	got := ParseFlight([]byte(`0:{"form":{"action":"/submit","method":"post"},"href":"/child"}`))
	byURL := make(map[string]base.Request, len(got))
	for _, request := range got {
		byURL[request.Raw] = request
	}
	if action, ok := byURL["/submit"]; !ok || action.Method != http.MethodPost || action.Evidence != "explicit-url-field" {
		t.Fatalf("form action = %+v, want explicit POST URL", action)
	}
	if link, ok := byURL["/child"]; !ok || link.Method != http.MethodGet {
		t.Fatalf("ordinary link = %+v, want GET", link)
	}
}
