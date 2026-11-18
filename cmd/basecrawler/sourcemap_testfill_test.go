package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/winezer0/basecrawler/testfill"
)

func runMapCLI(t *testing.T, seed string, extra ...string) ([]testfill.Confirmation, string) {
	t.Helper()
	tmp := t.TempDir()
	args := []string{"-u", seed, "-d", "0", "--max-urls", "1", "-c", "1", "--timeout", "20", "--max-body", "16777216",
		"--no-robots", "--no-sitemap", "--no-llms", "--no-fuzz", "--no-probe-openapi", "--no-route-expand",
		"--max-testfill", "200", "-s", "all", "-o", filepath.Join(tmp, "results.jsonl"), "--report", filepath.Join(tmp, "report.json"),
		"--testdata", "json", "--testdata-out", filepath.Join(tmp, "testfill.json")}
	args = append(args, extra...)
	encoded, _ := json.Marshal(args)
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCSVCLIHelperProcess$")
	cmd.Env = append(os.Environ(), "BASECRAWLER_CLI_HELPER=1", "BASECRAWLER_CLI_ARGS="+string(encoded))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("CLI: %v\n%s\n%s", err, stdout.String(), stderr.String())
	}
	data, err := os.ReadFile(filepath.Join(tmp, "testfill.json"))
	if err != nil {
		t.Fatal(err)
	}
	var confirmations []testfill.Confirmation
	if err := json.Unmarshal(data, &confirmations); err != nil {
		t.Fatal(err)
	}
	report, _ := os.ReadFile(filepath.Join(tmp, "report.json"))
	t.Logf("CLI report: %s\nstderr: %s", report, stderr.String())
	return confirmations, string(report)
}

func TestSourceMapDefaultCLITestfill(t *testing.T) {
	content := "const id = unknownID(); api.get(`/api/widgets/${id}`); api.post(`/api/widgets/${id}`, {name: 'value'}); api.put<Result<X>>(`/api/typed/${id}`); api.get(`/api/search?${query.toString()}`);"
	body, _ := json.Marshal(map[string]any{"version": 3, "sources": []string{"api.ts"}, "sourcesContent": []string{content}})
	var mu sync.Mutex
	var observed []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.js.map" {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(body)
			return
		}
		payload, _ := io.ReadAll(r.Body)
		mu.Lock()
		observed = append(observed, r.Method+" "+r.URL.String()+" "+string(payload))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	cfs, _ := runMapCLI(t, server.URL+"/index.js.map")
	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(observed, "\n")
	for _, want := range []string{"GET /api/widgets/1", `POST /api/widgets/1 {"name":"user1"}`, "PUT /api/typed/1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in actual requests:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "EXPR") || strings.Contains(joined, "/api/search") {
		t.Fatalf("sent unresolved URL: %s", joined)
	}
	s := testfill.Summarize(cfs)
	if s.Unresolved != 1 || s.Sent < 3 {
		t.Fatalf("bad CLI summary: %+v", s)
	}
	if s.Templates != 4 || s.TemplatesSent != 3 {
		t.Fatalf("lost template accounting: %+v", s)
	}
}

func TestDownloadedMapCLITestfill(t *testing.T) {
	fixture := os.Getenv("BASECRAWLER_SOURCE_MAP_FIXTURE")
	if fixture == "" {
		t.Skip("set BASECRAWLER_SOURCE_MAP_FIXTURE for downloaded map verification")
	}
	body, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.js.map" {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(body)
			return
		}
		if strings.Contains(r.URL.String(), "EXPR") || strings.ContainsAny(r.URL.Path, "{}") {
			t.Errorf("sent placeholder: %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	cfs, _ := runMapCLI(t, server.URL+"/index.js.map")
	t.Logf("downloaded map CLI testfill: %+v", testfill.Summarize(cfs))
	if s := testfill.Summarize(cfs); s.Sent < 20 || s.Templates < 60 || s.TemplatesFilled < 50 {
		t.Fatal("testfill did not send downloaded map templates")
	}
}

func TestLiveMapCLITestfill(t *testing.T) {
	seed := os.Getenv("BASECRAWLER_SOURCE_MAP_URL")
	if seed == "" {
		t.Skip("set BASECRAWLER_SOURCE_MAP_URL for live CLI verification")
	}
	extra := []string{"--rl", "2"}
	if proxy := os.Getenv("BASECRAWLER_TEST_PROXY"); proxy != "" {
		extra = append(extra, "--proxy", proxy)
	}
	cfs, _ := runMapCLI(t, seed, extra...)
	s := testfill.Summarize(cfs)
	t.Logf("live CLI testfill: %+v", s)
	if s.Sent == 0 {
		t.Fatal("live CLI did not submit testfill requests")
	}
	for _, c := range cfs {
		if c.Sent && strings.Contains(c.SentURL(), "EXPR") {
			t.Fatalf("submitted placeholder: %s", c.SentURL())
		}
	}
}
