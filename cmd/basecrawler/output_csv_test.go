package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/winezer0/basecrawler"
	"github.com/winezer0/basecrawler/base"
)

func TestCSVResultRecordRoundTrip(t *testing.T) {
	result := basecrawler.Result{
		URL:             "https://example.com/api?label=a,b",
		Method:          "POST",
		Source:          "testfill",
		Attribute:       "action",
		Tag:             "form",
		Depth:           2,
		StatusCode:      201,
		ContentType:     "application/json",
		Referer:         "https://example.com/page\nwith-line-break",
		Confidence:      "interface",
		Kind:            "curl",
		Params:          []string{"id", "filter,sort"},
		ParamValues:     []base.ParamValue{{Name: "role", Values: []string{"reader", "admin"}, Kind: "select"}},
		Raw:             "curl -X POST 'https://example.com/api'\n-H 'X-Test: a,b'",
		JSONBodyParams:  []string{"name"},
		APIBaseURL:      "https://api.example.com",
		APIBaseEvidence: "https://example.com/index.js",
		OriginalURL:     "https://example.com/api",
		Headers:         map[string]string{"Rsc": "1"},
	}
	record, err := csvResultRecord(result)
	if err != nil {
		t.Fatal(err)
	}
	if len(csvResultHeader()) != len(record) {
		t.Fatalf("header has %d columns, record has %d", len(csvResultHeader()), len(record))
	}

	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	if err := writer.Write(csvResultHeader()); err != nil {
		t.Fatal(err)
	}
	if err := writer.Write(record); err != nil {
		t.Fatal(err)
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		t.Fatal(err)
	}

	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("CSV rows = %d, want header and one result", len(rows))
	}
	if !reflect.DeepEqual(rows[0], csvResultHeader()) {
		t.Fatalf("header = %v", rows[0])
	}
	if !reflect.DeepEqual(rows[1], record) {
		t.Fatalf("round-tripped record differs\n got: %q\nwant: %q", rows[1], record)
	}
	if rows[1][11] != `["id","filter,sort"]` {
		t.Errorf("params column = %q", rows[1][11])
	}
	if rows[1][18] != `{"Rsc":"1"}` {
		t.Fatalf("request headers lost: %v", rows[1])
	}
	if rows[1][12] != `[{"name":"role","values":["reader","admin"],"kind":"select"}]` {
		t.Errorf("param_values column = %q", rows[1][12])
	}
	if rows[1][14] != `["name"]` || rows[1][15] != result.APIBaseURL || rows[1][16] != result.APIBaseEvidence || rows[1][17] != result.OriginalURL {
		t.Fatalf("lost API contract/evidence: %v", rows[1])
	}
}

func TestCSVCLIEndToEnd(t *testing.T) {
	var observedUA atomic.Value
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		observedUA.Store(r.UserAgent())
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<a href="/api/search?q=a,b">search</a>`)
	})
	mux.HandleFunc("/api/search", func(w http.ResponseWriter, r *http.Request) {
		observedUA.Store(r.UserAgent())
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	outputPath := filepath.Join(t.TempDir(), "results.csv")
	const wantUA = "basecrawler-cli-test/1.0"
	args := []string{
		"-u", server.URL + "/",
		"-d", "1",
		"-O", "csv",
		"-o", outputPath,
		"--ua", wantUA,
		"--no-robots",
		"--no-sitemap",
		"--no-fuzz",
		"--no-probe-openapi",
		"--no-route-expand",
		"--no-testfill",
		"--silent",
	}
	encodedArgs, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCSVCLIHelperProcess$")
	cmd.Env = append(os.Environ(),
		"BASECRAWLER_CLI_HELPER=1",
		"BASECRAWLER_CLI_ARGS="+string(encodedArgs),
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("CLI subprocess failed: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	if gotUA, ok := observedUA.Load().(string); !ok || gotUA != wantUA {
		t.Fatalf("request User-Agent = %q (received=%v), want %q", gotUA, ok, wantUA)
	}

	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read CSV output: %v", err)
	}
	rows, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
	if err != nil {
		t.Fatalf("parse CLI CSV output: %v\n%s", err, data)
	}
	if len(rows) < 3 {
		t.Fatalf("CSV has %d rows, want header plus seed and discovered API: %q", len(rows), data)
	}
	if !reflect.DeepEqual(rows[0], csvResultHeader()) {
		t.Fatalf("CSV header = %q, want %q", rows[0], csvResultHeader())
	}
	wantURL := server.URL + "/api/search?q=a,b"
	foundAPI := false
	for i, row := range rows {
		if len(row) != len(csvResultHeader()) {
			t.Fatalf("CSV row %d has %d columns, want %d: %q", i, len(row), len(csvResultHeader()), row)
		}
		if i > 0 && row[0] == wantURL {
			foundAPI = true
		}
	}
	if !foundAPI {
		t.Errorf("CSV output does not contain API URL %q: %q", wantURL, rows)
	}
	if !strings.Contains(string(data), `"`+wantURL+`"`) {
		t.Errorf("CSV output did not quote URL containing comma: %q", data)
	}
}

// TestCSVCLIHelperProcess runs the real CLI main function in an isolated test
// process so os.Exit and process-wide CLI state cannot affect the parent test.
func TestCSVCLIHelperProcess(t *testing.T) {
	if os.Getenv("BASECRAWLER_CLI_HELPER") != "1" {
		return
	}
	var args []string
	if err := json.Unmarshal([]byte(os.Getenv("BASECRAWLER_CLI_ARGS")), &args); err != nil {
		t.Fatalf("decode CLI arguments: %v", err)
	}
	os.Args = append([]string{"basecrawler"}, args...)
	main()
}
