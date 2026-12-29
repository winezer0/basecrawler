package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"golang.org/x/net/html"
)

func TestCSPOriginAndReportIdentity(t *testing.T) {
	base, _ := url.Parse("https://app.test/page")
	h := http.Header{}
	h.Set("Content-Security-Policy", "connect-src https://app.test:443 https://app.test:8443 http://app.test https://app.test/prefix/; report-uri https://app.test/report")
	got := map[string]string{}
	for _, hint := range cspHints(h, base) {
		got[hint.URL.String()] = hint.Kind
	}
	for _, target := range []string{"https://app.test:8443", "http://app.test", "https://app.test/prefix/"} {
		if got[target] != KindCSPSource {
			t.Errorf("source %s missing: %v", target, got)
		}
	}
	if got["https://app.test/report"] != KindCSPReport || len(got) != 4 {
		t.Fatalf("origin/report identity lost: %v", got)
	}
}

func TestMetaPolicyUsesOnlyEffectiveHeadSources(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<head>
<META HTTP-EQUIV="Content-Security-Policy" CONTENT="connect-src https://api.test; report-uri /ignored; report-to group; frame-ancestors https://parent.test; sandbox https://sandbox.test">
<meta http-equiv="Content-Security-Policy-Report-Only" content="connect-src https://not-effective.test">
<template><meta http-equiv="Content-Security-Policy" content="connect-src https://inert.test"></template>
</head><body><meta http-equiv="Content-Security-Policy" content="connect-src https://body.test"></body>`))
	if err != nil {
		t.Fatal(err)
	}
	base, _ := url.Parse("https://app.test/page")
	hints := cspHints(metaPolicyHeaders(doc), base)
	if len(hints) != 1 || hints[0].URL.String() != "https://api.test" || hints[0].Kind != KindCSPSource {
		t.Fatalf("ineffective meta policy promoted: %+v", hints)
	}
}

func TestCSPHintsDoNotReserveNavigationOrDispatchReports(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	trap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits["trap"]++
		mu.Unlock()
	}))
	defer trap.Close()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/page":
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Content-Security-Policy", "script-src "+server.URL+"/assets/app.js; report-uri "+server.URL+"/report /relative-report")
			fmt.Fprintf(w, `<head><base href="/assets/"><meta http-equiv="Content-Security-Policy" content="connect-src %s"></head><body><script src="app.js"></script><!-- <script src="/ghost.js"></script> --></body>`, trap.URL)
		case "/assets/app.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, "const loaded=true;")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	opts := testNoProbeOptions()
	opts.Concurrency = 1
	opts.RouteExec = false
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	results, err := c.Crawl(context.Background(), server.URL+"/page")
	if err != nil {
		t.Fatal(err)
	}
	meta, scriptHint, fetchedScript := false, false, false
	for _, result := range results {
		if result.Kind == KindCSPSource || result.Kind == KindCSPReport {
			if result.StatusCode != 0 || result.Method != "" {
				t.Fatalf("policy hint looks executed: %+v", result)
			}
			meta = meta || strings.HasPrefix(result.Source, "csp-meta:")
			scriptHint = scriptHint || result.URL == server.URL+"/assets/app.js"
		}
		fetchedScript = fetchedScript || result.URL == server.URL+"/assets/app.js" && result.StatusCode == 200
	}
	mu.Lock()
	defer mu.Unlock()
	if !meta || !scriptHint || !fetchedScript || hits["/assets/app.js"] != 1 || hits["/report"] != 0 || hits["/relative-report"] != 0 || hits["/ghost.js"] != 0 || hits["/assets/"] != 0 || hits["trap"] != 0 {
		t.Fatalf("hint/navigation contract failed: meta=%v scriptHint=%v fetched=%v hits=%v", meta, scriptHint, fetchedScript, hits)
	}
}
