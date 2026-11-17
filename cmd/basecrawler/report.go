package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/winezer0/basecrawler"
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

func writeCompletionReport(path string, r basecrawler.Completion, elapsed time.Duration) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(struct {
		Completion     basecrawler.Completion `json:"completion"`
		ElapsedSeconds float64                `json:"elapsed_seconds"`
	}{r, elapsed.Seconds()}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0644)
}
