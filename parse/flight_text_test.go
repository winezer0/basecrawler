package parse

import (
	"encoding/json"
	"testing"
)

func TestFlightRenderedTextAndFilenameAreClues(t *testing.T) {
	// A real code example and a code block title, alongside real resource links.
	model := `["$","div",null,{"children":[["$","code",null,{"children":"/_next/-/page/index.js"}],["$","span",null,{"filename":"/app/actions.js","textToCopy":["/api/example"]}],["$","a",null,{"href":"/app/actions.js","children":"/app/actions.js"}],["$","script",null,{"src":"/_next/static/real.js"}]]}]`
	got := ParseFlight([]byte("0:" + model + "\n"))
	clues, links := map[string]bool{}, map[string]bool{}
	for _, r := range got {
		if r.Confidence == "clue" {
			clues[r.Raw] = true
		} else {
			links[r.Raw] = true
		}
	}
	if !clues["/_next/-/page/index.js"] || !clues["/app/actions.js"] || !clues["/api/example"] {
		t.Fatalf("missing text evidence: %+v", got)
	}
	if links["/_next/-/page/index.js"] || links["/api/example"] || !links["/app/actions.js"] || !links["/_next/static/real.js"] {
		t.Fatalf("incorrect navigation classification: %+v", got)
	}
	encoded, _ := json.Marshal("0:" + model + "\n")
	inline := FromNextFlight("self.__next_f.push([1," + string(encoded) + "])")
	foundLink := false
	for _, r := range inline {
		if r.Raw == "/app/actions.js" && r.Confidence == "" {
			foundLink = true
		}
		if r.Raw == "/_next/-/page/index.js" && r.Confidence != "clue" {
			t.Fatalf("inline text upgraded to chunk: %+v", r)
		}
	}
	if !foundLink {
		t.Fatal("rendered text suppressed a real href to the same URL")
	}
}
