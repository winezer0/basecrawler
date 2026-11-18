package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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
		"-s", "all", "-o", filepath.Join(tmp, "results.jsonl"), "--report", filepath.Join(tmp, "report.json"),
		"--testdata", "json", "--testdata-out", filepath.Join(tmp, "testfill.json")}
	args = append(args, extra...)
	encoded, _ := json.Marshal(args)
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Second)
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
	t.Logf("CLI stderr: %s", stderr.String())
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
	if s.Templates != 10 || s.TemplatesSent != 9 {
		t.Fatalf("lost template accounting: %+v", s)
	}
}

func TestSourceMapConfiguredAPIHostCLITestfill(t *testing.T) {
	content := `const api=axios.create({baseURL:import.meta.env.VITE_API_BASE_URL}); const id=unknownID(); api.get('/api/widgets/'+id);`
	body, _ := json.Marshal(map[string]any{"version": 3, "sources": []string{"api.ts"}, "sourcesContent": []string{content}})
	var server *httptest.Server
	var mu sync.Mutex
	var sent []string
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.js.map":
			w.Header().Set("Content-Type", "application/json")
			w.Write(body)
		case "/index.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprintf(w, `const api=axios.create({baseURL:%q});`, server.URL+"/v2")
		default:
			mu.Lock()
			sent = append(sent, r.URL.Path)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"ok":true}`)
		}
	}))
	defer server.Close()
	cfs, _ := runMapCLI(t, server.URL+"/index.js.map", "--max-urls", "2")
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 3 {
		t.Fatalf("expected three test cases: sent=%v summary=%+v", sent, testfill.Summarize(cfs))
	}
	for _, path := range sent {
		if !strings.HasPrefix(path, "/v2/api/widgets/") {
			t.Fatalf("sent to frontend or wrong base: %v", sent)
		}
	}
}

func TestSourceMapMultipleClientsSendToOwnHosts(t *testing.T) {
	var mu sync.Mutex
	counts := map[string]int{}
	backend := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || !strings.HasPrefix(r.URL.Path, "/api/items/") || r.Header.Get("Content-Type") != "application/json" || !strings.Contains(string(body), "name") {
				t.Errorf("wrong %s contract: %s %s %s", name, r.Method, r.URL, body)
			}
			mu.Lock()
			counts[name]++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"ok":true}`)
		}))
	}
	a, b := backend("a"), backend("b")
	defer a.Close()
	defer b.Close()
	body, _ := json.Marshal(map[string]any{"version": 3, "sources": []string{"src/clients.ts", "src/api.ts"}, "sourcesContent": []string{
		fmt.Sprintf(`export const a=axios.create({baseURL:%q});export const b=axios.create({baseURL:%q});`, a.URL, b.URL),
		"import {a as first,b as second} from './clients';const id=unknownID();first.post(`/api/items/${id}`,{name:'x'});second.post(`/api/items/${id}`,{name:'x'});",
	}})
	seed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/index.js.map" {
			t.Errorf("sent unresolved API to frontend %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	}))
	defer seed.Close()
	cfs, _ := runMapCLI(t, seed.URL+"/index.js.map")
	mu.Lock()
	defer mu.Unlock()
	if counts["a"] != 3 || counts["b"] != 3 || testfill.Summarize(cfs).Sent != 6 {
		t.Fatalf("client routing: %v summary=%+v", counts, testfill.Summarize(cfs))
	}
}

func TestCLIInterfaceCasesBeyond200(t *testing.T) {
	for _, tc := range []struct {
		interfaces, cases int
		extra             []string
	}{
		{75, 3, nil},
		{1, 5, []string{"--max-cases-per-interface", "5"}},
	} {
		t.Run(fmt.Sprintf("%d_interfaces_%d_cases", tc.interfaces, tc.cases), func(t *testing.T) {
			var js strings.Builder
			js.WriteString("const id = unknownID();")
			for i := 0; i < tc.interfaces; i++ {
				fmt.Fprintf(&js, "api.get(`/api/entity%d/${id}`);", i)
			}
			body, _ := json.Marshal(map[string]any{"version": 3, "sources": []string{"api.ts"}, "sourcesContent": []string{js.String()}})
			var mu sync.Mutex
			observed := map[string]bool{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/index.js.map" {
					w.Header().Set("Content-Type", "application/octet-stream")
					w.Write(body)
					return
				}
				mu.Lock()
				observed[r.Method+" "+r.URL.String()] = true
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"ok":true}`))
			}))
			defer server.Close()
			cfs, report := runMapCLI(t, server.URL+"/index.js.map", tc.extra...)
			if s := testfill.Summarize(cfs); s.Sent != tc.interfaces*tc.cases || s.Interfaces != tc.interfaces {
				t.Fatalf("wrong coverage: %+v", s)
			}
			mu.Lock()
			count := len(observed)
			mu.Unlock()
			if count != tc.interfaces*tc.cases {
				t.Fatalf("received %d distinct requests", count)
			}
			if !strings.Contains(report, "interface_coverage") {
				t.Fatal("missing per-interface report")
			}
		})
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
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.js.map" {
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(body)
			return
		}
		if r.URL.Path == "/index.js" {
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprintf(w, `const api=axios.create({baseURL:%q});`, server.URL)
			return
		}
		if strings.Contains(r.URL.String(), "EXPR") || strings.ContainsAny(r.URL.Path, "{}") {
			t.Errorf("sent placeholder: %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	cfs, _ := runMapCLI(t, server.URL+"/index.js.map", "--max-urls", "2")
	summary := testfill.Summarize(cfs)
	t.Logf("downloaded map CLI: interfaces=%d generated=%d sent=%d templatesSent=%d unresolved=%d skipReasons=%v", summary.Interfaces, summary.Generated, summary.Sent, summary.TemplatesSent, summary.Unresolved, summary.SkipReasons)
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
	t.Logf("live CLI: interfaces=%d generated=%d sent=%d templatesSent=%d unresolved=%d skipReasons=%v", s.Interfaces, s.Generated, s.Sent, s.TemplatesSent, s.Unresolved, s.SkipReasons)
	if s.Sent == 0 {
		t.Fatal("live CLI did not submit testfill requests")
	}
	for _, c := range cfs {
		if c.Sent && strings.Contains(c.SentURL(), "EXPR") {
			t.Fatalf("submitted placeholder: %s", c.SentURL())
		}
	}
}
