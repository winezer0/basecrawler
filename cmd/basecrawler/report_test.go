package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/winezer0/basecrawler"
	"github.com/winezer0/basecrawler/testfill"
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

func TestCompletionReportSeparatesGeneratedAndSentTestfillCases(t *testing.T) {
	p := filepath.Join(t.TempDir(), "report.json")
	want := testfill.Summary{Generated: 4, Filled: 3, Sent: 2, Skipped: 1, Unresolved: 1, Failed: 1}
	if err := writeCompletionReport(p, basecrawler.Completion{}, 2*time.Second, runDiagnostics{
		CrawlSeconds: 1, GenerateSeconds: .1, SendSeconds: .9, Testfill: &want,
	}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Diagnostics struct {
			CrawlSeconds    float64          `json:"crawl_seconds"`
			GenerateSeconds float64          `json:"generate_seconds"`
			SendSeconds     float64          `json:"send_seconds"`
			Testfill        testfill.Summary `json:"testfill"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.Diagnostics.Testfill.Generated != 4 || got.Diagnostics.Testfill.Filled != 3 || got.Diagnostics.Testfill.Sent != 2 || got.Diagnostics.Testfill.Skipped != 1 {
		t.Fatalf("generated/filled/sent counters were merged or lost: %+v", got.Diagnostics.Testfill)
	}
	if got.Diagnostics.GenerateSeconds != .1 || got.Diagnostics.SendSeconds != .9 {
		t.Fatalf("generation and send durations were merged: %+v", got.Diagnostics)
	}
}
