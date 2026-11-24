package basecrawler

import (
	"encoding/json"
	internal "github.com/winezer0/basecrawler/internal/crawler"
	"testing"
)

func TestPublicResultRetainsConditionalEvidence(t *testing.T) {
	got := resultFromEngine(internal.Result{URL: "https://example.test/api", Conditional: true, Confidence: "clue", Evidence: "request-call"})
	if !got.Conditional {
		t.Fatal("conditional metadata lost")
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err = json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["conditional"] != true || fields["confidence"] != "clue" {
		t.Fatalf("JSON metadata lost: %s", data)
	}
}
