package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/winezer0/basecrawler"
	"github.com/winezer0/basecrawler/base"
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
	out.write(basecrawler.Discovery{
		URL: "http://t/shared", Method: "POST", Params: []string{"q"},
		Headers: map[string]string{"X-Mode": "test"}, Referer: "http://t/page", Source: "form",
		ParamValues: []base.ParamValue{{Name: "q", Values: []string{"one"}}},
	})
	if err := out.close(); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	var row map[string]any
	if err := json.Unmarshal(data, &row); err != nil {
		t.Fatal(err)
	}
	if row["event"] != "discovery" || row["method"] != "POST" || row["url"] != "http://t/shared" {
		t.Fatalf("bad evidence: %s", data)
	}
	if _, exists := row["params"]; !exists {
		t.Fatalf("request parameters missing: %s", data)
	}
	if _, exists := row["headers"]; !exists {
		t.Fatalf("request headers missing: %s", data)
	}
	if _, exists := row["status"]; exists {
		t.Fatalf("discovery acquired status: %s", data)
	}
}
