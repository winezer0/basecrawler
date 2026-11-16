package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/winezer0/basecrawler"
)

func TestDiscoveryOutputIsSeparateAndMarked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "edges.jsonl")
	if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := openDiscoveries(path, path); err == nil {
		t.Fatal("same file accepted")
	}
	data, _ := os.ReadFile(path)
	if string(data) != "original" {
		t.Fatal("collision truncated output")
	}
	out, err := openDiscoveries(path, "")
	if err != nil {
		t.Fatal(err)
	}
	out.write(basecrawler.Result{URL: "http://t/shared", Method: "POST", Referer: "http://t/page", Source: "form"})
	if err := out.close(); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	var row map[string]any
	if err := json.Unmarshal(data, &row); err != nil {
		t.Fatal(err)
	}
	if row["event"] != "discovery" || row["method"] != "POST" {
		t.Fatalf("bad evidence: %s", data)
	}
	if _, exists := row["status"]; exists {
		t.Fatalf("discovery acquired status: %s", data)
	}
}
