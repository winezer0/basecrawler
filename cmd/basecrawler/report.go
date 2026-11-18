package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/winezer0/basecrawler"
	"github.com/winezer0/basecrawler/testfill"
)

func validateReportPath(path string, outputs ...string) error {
	if path == "" {
		return nil
	}
	a, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	for _, other := range outputs {
		if other == "" {
			continue
		}
		b, err := filepath.Abs(other)
		if err != nil {
			return err
		}
		if strings.EqualFold(a, b) {
			return fmt.Errorf("--report must differ from result and discovery outputs")
		}
	}
	return nil
}

type runDiagnostics struct {
	CrawlSeconds    float64           `json:"crawl_seconds"`
	GenerateSeconds float64           `json:"generate_seconds"`
	SendSeconds     float64           `json:"send_seconds"`
	Testfill        *testfill.Summary `json:"testfill,omitempty"`
}

func writeCompletionReport(path string, r basecrawler.Completion, elapsed time.Duration, diagnostics ...runDiagnostics) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	var detail *runDiagnostics
	if len(diagnostics) > 0 {
		detail = &diagnostics[0]
	}
	data, err := json.MarshalIndent(struct {
		Completion     basecrawler.Completion `json:"completion"`
		ElapsedSeconds float64                `json:"elapsed_seconds"`
		Diagnostics    *runDiagnostics        `json:"diagnostics,omitempty"`
	}{r, elapsed.Seconds(), detail}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0644)
}
