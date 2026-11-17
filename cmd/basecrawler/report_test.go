package main

import (
	"encoding/json"
	"github.com/winezer0/basecrawler"
	"os"
	"path/filepath"
	"testing"
)

func TestCompletionReport(t *testing.T) {
	p := filepath.Join(t.TempDir(), "report.json")
	if validateReportPath(p, p) == nil {
		t.Fatal("overlapping outputs accepted")
	}
	if err := writeCompletionReport(p, basecrawler.Completion{Status: "limited", Reasons: []basecrawler.CompletionReason{{Code: "url_limit", Count: 1}}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Completion basecrawler.Completion `json:"completion"`
	}
	if err = json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	if r.Completion.Complete || r.Completion.Status != "limited" || len(r.Completion.Reasons) != 1 {
		t.Fatalf("bad report: %+v", r)
	}
}
