package parse

import (
	"os"
	"strings"
	"testing"
)

// TestFromSourceMap 覆盖 sources 的归一化。
//
// 只有 webpack 伪协议里的绝对路径能还原成站点可访问的地址，
// 构建机上的相对源码路径（../src/x.ts）部署后并不存在，必须跳过。
func TestFromSourceMap(t *testing.T) {
	body := []byte(`{
	  "version": 3,
	  "sources": [
	    "webpack:///src/api/order.js",
	    "webpack://app/./src/x.js",
	    "webpack:///./src/y.js",
	    "../src/local-only.ts",
	    "node_modules/react/index.js",
	    ""
	  ],
	  "mappings": "AAAA"
	}`)

	got := raws(FromSourceMap(body))
	want := []string{"/src/api/order.js", "/src/x.js", "/src/y.js"}

	if len(got) != len(want) {
		t.Fatalf("期望 %d 条，实际 %d 条：%v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 条期望 %s，实际 %s", i, want[i], got[i])
		}
	}
}

// TestLooksLikeSourceMap 锁定判定口径：后缀优先，内容兜底，不误伤普通 JSON。
func TestLooksLikeSourceMap(t *testing.T) {
	cases := []struct {
		path string
		body string
		want bool
	}{
		{"/app.js.map", "", true},
		{"/x", `{"version":3,"sources":["a"]}`, true},
		{"/api/orders", `{"version":"1.0","sources":[]}`, true},
		{"/api/orders", `{"items":[1,2],"total":3}`, false},
		{"/x", `{"sources":[]}`, false},
	}
	for _, c := range cases {
		if got := LooksLikeSourceMap(c.path, []byte(c.body)); got != c.want {
			t.Errorf("LooksLikeSourceMap(%q, %q) = %v, want %v", c.path, c.body, got, c.want)
		}
	}
}

func TestFromSourceMapExtractsEmbeddedContentAndSkipsUnavailableSources(t *testing.T) {
	body := []byte(`{
	  "version": 3,
	  "sources": [
	    "webpack://webpack/runtime/get_default_export",
	    "../../../src/api/orders.ts",
	    "webpack://app/./src/api/users.ts",
	    "https://cdn.example.test/assets/library.js",
	    "node_modules/example/index.js"
	  ],
	  "sourcesContent": [
	    "// webpack runtime source",
	    "const endpoint = '/api/orders'; fetch(endpoint);",
	    "axios.get('/api/users');",
	    null,
	    "fetch('/api/from-vendor-demo');"
	  ]
	}`)

	got := FromSourceMap(body)
	seen := make(map[string]bool, len(got))
	for _, req := range got {
		seen[req.Raw] = true
	}
	for _, want := range []string{"/api/orders", "/api/users", "https://cdn.example.test/assets/library.js"} {
		if !seen[want] {
			t.Errorf("missing candidate %q in %+v", want, got)
		}
	}
	for _, unwanted := range []string{
		"/runtime/get_default_export",
		"/src/api/orders.ts",
		"/src/api/users.ts",
		"/api/from-vendor-demo",
	} {
		if seen[unwanted] {
			t.Errorf("unexpected source URL %q in %+v", unwanted, got)
		}
	}
	for _, req := range got {
		if req.Raw == "/api/orders" || req.Raw == "/api/users" {
			if req.Source != "sourcemap:content" || req.Attribute != "sourcesContent" {
				t.Errorf("embedded source provenance lost: %+v", req)
			}
		}
	}
}

func TestFromSourceMapResolvesHTTPSourceRoot(t *testing.T) {
	body := []byte(`{"version":3,"sourceRoot":"https://cdn.example.test/build/","sources":["app.js"],"sourcesContent":[null]}`)
	got := raws(FromSourceMap(body))
	want := []string{"https://cdn.example.test/build/app.js"}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// TestDownloadedSourceMapLocalDebug can be enabled with
// BASECRAWLER_SOURCE_MAP_FIXTURE pointing at a downloaded v3 map.
func TestDownloadedSourceMapLocalDebug(t *testing.T) {
	fixture := os.Getenv("BASECRAWLER_SOURCE_MAP_FIXTURE")
	if fixture == "" {
		t.Skip("set BASECRAWLER_SOURCE_MAP_FIXTURE to run the local map debug test")
	}
	body, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	got := FromSourceMap(body)
	apiCandidates, contentCandidates := 0, 0
	for _, req := range got {
		if strings.HasPrefix(req.Raw, "/api/") || strings.HasPrefix(req.Raw, "/v1/") {
			apiCandidates++
		}
		if req.Source == "sourcemap:content" {
			contentCandidates++
		}
		if strings.Contains(req.Raw, "/runtime/") {
			t.Errorf("webpack runtime leaked as a URL: %s", req.Raw)
		}
	}
	t.Logf("map bytes=%d candidates=%d API-like=%d from sourcesContent=%d", len(body), len(got), apiCandidates, contentCandidates)
	if apiCandidates < 50 {
		t.Fatalf("too few API-like candidates from embedded source: %d", apiCandidates)
	}
	if contentCandidates == 0 {
		t.Fatal("no candidates retained sourcesContent provenance")
	}
}
