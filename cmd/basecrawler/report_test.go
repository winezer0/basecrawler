package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/winezer0/basecrawler"
)

func TestCompletionReport(t *testing.T) {
	p := filepath.Join(t.TempDir(), "report.json")
	if validateReportPath(p, p) == nil {
		t.Fatal("overlapping outputs accepted")
	}
	if err := writeCompletionReport(p, basecrawler.Completion{Status: "limited", Reasons: []basecrawler.CompletionReason{{Code: "url_limit", Count: 1}}}, 1250*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Completion     basecrawler.Completion `json:"completion"`
		ElapsedSeconds float64                `json:"elapsed_seconds"`
	}
	if err = json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	if r.Completion.Complete || r.Completion.Status != "limited" || len(r.Completion.Reasons) != 1 {
		t.Fatalf("bad report: %+v", r)
	}
	if r.ElapsedSeconds != 1.25 {
		t.Fatalf("elapsed_seconds = %v, want 1.25", r.ElapsedSeconds)
	}
}
