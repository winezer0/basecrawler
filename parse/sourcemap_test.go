package parse

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsast"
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
		{"/api/map", `{"version":3,"sections":[{"offset":{"line":0,"column":0},"map":{"version":3,"sources":["a.js"]}}]}`, true},
	}
	for _, c := range cases {
		if got := LooksLikeSourceMap(c.path, []byte(c.body)); got != c.want {
			t.Errorf("LooksLikeSourceMap(%q, %q) = %v, want %v", c.path, c.body, got, c.want)
		}
	}
}

func TestFromIndexedSourceMapSections(t *testing.T) {
	body := []byte(`{
	  "version": 3,
	  "sections": [
	    {"offset":{"line":0,"column":0},"map":{"version":3,"sources":["src/users.ts"],"sourcesContent":["fetch('/api/users');"]}},
	    {"offset":{"line":20,"column":0},"map":{"version":3,"sources":["src/orders.ts"],"sourcesContent":["axios.post('/api/orders', {id: 1});"]}}
	  ]
	}`)
	got := FromSourceMap(body)
	want := map[string]string{"GET\x00/api/users": "sourcemap:content", "POST\x00/api/orders": "sourcemap:content"}
	for _, req := range got {
		key := req.Method + "\x00" + req.Raw
		if source, ok := want[key]; ok {
			if req.Source != source {
				t.Errorf("%s provenance = %q, want %q", key, req.Source, source)
			}
			delete(want, key)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing indexed-map API candidates %v; got %+v", want, got)
	}
}

func TestIndexedSourceMapExternalSectionsAreResourceRequests(t *testing.T) {
	body := []byte(`{"version":3,"sections":[{"offset":{"line":0,"column":0},"url":"../maps/part.map"},{"offset":{"line":10,"column":0},"url":"data:application/json,{}"}]}`)
	got := FromSourceMap(body)
	if len(got) != 1 {
		t.Fatalf("got %d section requests, want one: %+v", len(got), got)
	}
	if got[0].Raw != "../maps/part.map" || got[0].Source != "sourcemap:section" || got[0].Kind != "resource" {
		t.Fatalf("external map section metadata = %+v", got[0])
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

func TestFromSourceMapSkipsEmbeddedModuleChunksButKeepsAPIRequests(t *testing.T) {
	content := `import DOMAPI from "../src/DOMAPI"; import("../src/Events"); fetch("/api/orders");`
	body, err := json.Marshal(map[string]any{
		"version":        3,
		"sources":        []string{"webpack://app/./src/app.js"},
		"sourcesContent": []string{content},
	})
	if err != nil {
		t.Fatal(err)
	}

	opts := Options{
		JSMode:    JSModeAST,
		JSExtract: jsast.Auto,
	}

	got := FromSourceMapWithOptionsAndLimits(body, opts, nil)
	for _, req := range got {
		if req.Kind == "chunk" || strings.Contains(req.Raw, "/src/DOMAPI") || strings.Contains(req.Raw, "/src/Events") {
			t.Fatalf("embedded module specifier leaked as a fetchable URL: %+v", req)
		}
		if req.Raw == "/api/orders" {
			if req.Source != "sourcemap:content" || req.Attribute != "sourcesContent" || req.Evidence != "request-call" {
				t.Fatalf("API request provenance was not preserved: %+v", req)
			}
			return
		}
	}
	t.Fatalf("embedded API request was lost: %+v", got)
}

func TestFromSourceMapDropsUnverifiedImportedHelperCalls(t *testing.T) {
	body, err := json.Marshal(map[string]any{
		"version": 3,
		"sources": []string{
			"webpack://app/./src/page.ts",
			"webpack://app/./src/labels.ts",
		},
		"sourcesContent": []string{
			`import { label } from "./labels"; label("/_nuxt/ArrayReader"); label("/api/display-label"); fetch("/api/orders");`,
			`export function label(value: string) { return value; }`,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	opts := Options{JSMode: JSModeAST, JSExtract: jsast.Auto}
	got := FromSourceMapWithOptionsAndLimits(body, opts, nil)
	var directRequest bool
	for _, req := range got {
		if req.Raw == "/_nuxt/ArrayReader" || req.Raw == "/api/display-label" || req.Evidence == "call-candidate" {
			t.Errorf("unverified imported helper leaked as a request clue: %+v", req)
		}
		if req.Raw == "/api/orders" && req.Evidence == "request-call" {
			directRequest = true
		}
	}
	if !directRequest {
		t.Fatalf("direct network call was lost while filtering helper arguments: %+v", got)
	}
}

func TestFromSourceMapResolvesVerifiedImportedHelper(t *testing.T) {
	body := sourceMapMultiModuleBody(t, map[string]string{
		"src/page.ts":    `import { submit as sendOrder } from "./helpers"; sendOrder("/api/orders", {id: 7});`,
		"src/helpers.ts": `export const submit = (path, payload) => { return fetch(path, {method: "POST", body: JSON.stringify(payload)}); };`,
	})
	got := FromSourceMapWithOptionsAndLimits(body, Options{JSMode: JSModeAST, JSExtract: jsast.Auto}, nil)
	var found *base.Request
	for i := range got {
		if got[i].Raw == "/api/orders" && got[i].Method == "POST" && got[i].Evidence == "request-call" {
			found = &got[i]
		}
	}
	if found == nil {
		t.Fatalf("verified imported request was not promoted: %+v", got)
	}
	if len(found.JSONBodyParams) != 1 || found.JSONBodyParams[0] != "id" {
		t.Fatalf("JSON body evidence was not preserved: %+v", *found)
	}
}

func TestFromSourceMapResolvesReexportedHelperAndKeepsUnknownMethod(t *testing.T) {
	body := sourceMapMultiModuleBody(t, map[string]string{
		"src/page.ts":      `import load from "./aliases"; load("/api/report");`,
		"src/aliases.ts":   `import { read } from "./transport"; export { read as default };`,
		"src/transport.ts": `export function read(path) { return axios.request({url: path}); }`,
	})
	got := FromSourceMapWithOptionsAndLimits(body, Options{JSMode: JSModeAST, JSExtract: jsast.Auto}, nil)
	for _, req := range got {
		if req.Raw == "/api/report" && req.Evidence == "request-call" {
			if req.Method != "" {
				t.Fatalf("unknown helper method was guessed as %q: %+v", req.Method, req)
			}
			return
		}
	}
	t.Fatalf("re-exported verified helper was not promoted: %+v", got)
}

func TestFromSourceMapResolvesNestedHelperAndQueryParams(t *testing.T) {
	body := sourceMapMultiModuleBody(t, map[string]string{
		"src/page.ts":      `import load from "./loader"; load("/api/search", {page: 3});`,
		"src/loader.ts":    `import { send } from "./transport"; export default function load(path, query) { return send(path, query); }`,
		"src/transport.ts": `export function send(path, query) { return axios.get(path, {params: query}); }`,
	})
	got := FromSourceMapWithOptionsAndLimits(body, Options{JSMode: JSModeAST, JSExtract: jsast.Auto}, nil)
	for _, req := range got {
		if req.Raw == "/api/search" && req.Method == "GET" && req.Evidence == "request-call" {
			if len(req.Params) != 1 || req.Params[0] != "page" {
				t.Fatalf("query parameter evidence was not propagated: %+v", req)
			}
			return
		}
	}
	t.Fatalf("nested imported request helper was not resolved: %+v", got)
}

func TestFromSourceMapResolvesImportedHelperWithNonFirstURLParameter(t *testing.T) {
	body := sourceMapMultiModuleBody(t, map[string]string{
		"src/page.ts":   `import { load } from "./loader"; load({page: 3}, "/api/search");`,
		"src/loader.ts": `export function load(query, path) { return axios.get(path, {params: query}); }`,
	})
	got := FromSourceMapWithOptionsAndLimits(body, Options{JSMode: JSModeAST, JSExtract: jsast.Auto}, nil)
	for _, req := range got {
		if req.Raw == "/api/search" && req.Method == "GET" && req.Evidence == "request-call" {
			if len(req.Params) != 1 || req.Params[0] != "page" {
				t.Fatalf("query parameters were not preserved for a non-first URL argument: %+v", req)
			}
			return
		}
	}
	t.Fatalf("imported request helper with a non-first URL argument was not resolved: %+v", got)
}

func TestFromSourceMapBindsConfiguredClientInsideImportedHelper(t *testing.T) {
	body := sourceMapMultiModuleBody(t, map[string]string{
		"src/page.ts":   `import { load } from "./api"; load("/orders");`,
		"src/api.ts":    `import { client } from "./client"; export function load(path) { return client.get(path); }`,
		"src/client.ts": `import axios from "axios"; const api = axios.create({baseURL: "https://api.example.test/v1"}); export {api as client};`,
	})
	got := FromSourceMapWithOptionsAndLimits(body, Options{JSMode: JSModeAST, JSExtract: jsast.Auto}, nil)
	for _, req := range got {
		if req.Raw == "https://api.example.test/v1/orders" && req.Method == "GET" && req.Evidence == "request-call" {
			return
		}
	}
	t.Fatalf("configured client base was not applied to imported helper: %+v", got)
}

func TestFromSourceMapDoesNotTreatApplicationGetAsNetworkSink(t *testing.T) {
	body := sourceMapMultiModuleBody(t, map[string]string{
		"src/page.ts":   `import { label } from "./labels"; label("/api/display-label");`,
		"src/labels.ts": `export function label(path) { return routeStore.get(path); }`,
	})
	got := FromSourceMapWithOptionsAndLimits(body, Options{JSMode: JSModeAST, JSExtract: jsast.Auto}, nil)
	for _, req := range got {
		if req.Raw == "/api/display-label" || req.Evidence == "call-candidate" {
			t.Fatalf("application data lookup was misclassified as a request: %+v", req)
		}
	}
}

func TestFromSourceMapDoesNotTreatGenericClientNamesAsNetworkSinks(t *testing.T) {
	for _, receiver := range []string{"api", "client"} {
		t.Run(receiver, func(t *testing.T) {
			body := sourceMapMultiModuleBody(t, map[string]string{
				"src/page.ts":   `import { label } from "./labels"; label("/api/display-label");`,
				"src/labels.ts": `export function label(path) { return ` + receiver + `.get(path); }`,
			})
			got := FromSourceMapWithOptionsAndLimits(body, Options{JSMode: JSModeAST, JSExtract: jsast.Auto}, nil)
			for _, req := range got {
				if req.Raw == "/api/display-label" && req.Evidence == "request-call" {
					t.Fatalf("ordinary %s.get helper was misclassified as a network sink: %+v", receiver, req)
				}
			}
		})
	}
}

func TestFromSourceMapSuppressesUnresolvedAmbiguousAndCyclicHelpers(t *testing.T) {
	cases := []struct {
		name string
		doc  map[string]string
	}{
		{
			name: "missing source",
			doc:  map[string]string{"src/page.ts": `import { load } from "./missing"; load("/api/missing");`},
		},
		{
			name: "ambiguous source",
			doc: map[string]string{
				"src/page.ts":   `import { load } from "./helper"; load("/api/ambiguous");`,
				"src/helper.js": `export function load(path) { return fetch(path); }`,
				"src/helper.ts": `export function load(path) { return path; }`,
			},
		},
		{
			name: "cyclic reexport",
			doc: map[string]string{
				"src/page.ts":   `import { load } from "./first"; load("/api/cycle");`,
				"src/first.ts":  `export { load } from "./second";`,
				"src/second.ts": `export { load } from "./first";`,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := sourceMapMultiModuleBody(t, tc.doc)
			got := FromSourceMapWithOptionsAndLimits(body, Options{JSMode: JSModeAST, JSExtract: jsast.Auto}, nil)
			for _, req := range got {
				if req.Evidence == "call-candidate" || req.Raw == "/api/missing" || req.Raw == "/api/ambiguous" || req.Raw == "/api/cycle" {
					t.Fatalf("unverified helper was retained: %+v", req)
				}
			}
		})
	}
}

func sourceMapMultiModuleBody(t *testing.T, contents map[string]string) []byte {
	t.Helper()
	sources := make([]string, 0, len(contents))
	values := make([]string, 0, len(contents))
	for source, content := range contents {
		sources = append(sources, source)
		values = append(values, content)
	}
	body, err := json.Marshal(map[string]any{"version": 3, "sources": sources, "sourcesContent": values})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestSourceMapLiteralClueDoesNotInventGET(t *testing.T) {
	content := `<template><form action="/api/search" method="post"></form></template>`
	requests := sourceMapAPILiterals(content, "src/page.vue")
	if len(requests) != 1 || requests[0].Raw != "/api/search" {
		t.Fatalf("form action clue = %+v, want one /api/search clue", requests)
	}
	if requests[0].Method != "" || requests[0].Confidence != "clue" {
		t.Fatalf("standalone form action should not claim a request method: %+v", requests[0])
	}

	gotFromMap := FromSourceMapWithOptionsAndLimits(sourceMapBody(t, "src/page.vue", content), Options{
		JSMode:    JSModeAST,
		JSExtract: jsast.Auto,
	}, nil)
	if len(gotFromMap) != 1 || gotFromMap[0].Raw != "/api/search" || gotFromMap[0].Method != "" {
		t.Fatalf("standalone API literal should remain methodless in the map result: %+v", gotFromMap)
	}

	extractor := &sourceMapExtractor{
		seen:       make(map[string]struct{}),
		seenRaw:    make(map[string]struct{}),
		seenShapes: make(map[string]bool),
	}
	extractor.add(requests[0])
	if extractor.out[0].Method != "" {
		t.Fatalf("source-map aggregation invented a method: %+v", extractor.out[0])
	}
}

func sourceMapBody(t *testing.T, sourceName, content string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"version":        3,
		"sources":        []string{sourceName},
		"sourcesContent": []string{content},
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestFromSourceMapResolvesHTTPSourceRoot(t *testing.T) {
	body := []byte(`{"version":3,"sourceRoot":"https://cdn.example.test/build/","sources":["app.js"],"sourcesContent":[null]}`)
	got := raws(FromSourceMap(body))
	want := []string{"https://cdn.example.test/build/app.js"}
	if len(got) != len(want) || got[0] != want[0] {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestSourceMapAPILiteralsRecoversStaticAndTemplateRoutes(t *testing.T) {
	content := strings.Join([]string{
		`// "/api/comment-only"`,
		`const staticPath = "/api/users";`,
		"const dynamicPath = `/api/users/${tenant.id}?page=${page}`;",
		`const versionedPath = "/v2/orders";`,
		`const trailingSlashPath = "/v1/orders/";`,
		`const escapedPath = "\/api\/escaped";`,
		`const templatePath = "/api/files/:fileID";`,
		`const incompletePrefix = "/api/";`,
		`const incompleteVersionPrefix = "/v1/";`,
		`const notAPI = "/apiary/users";`,
		`const ordinaryRoute = "/about/team";`,
		`const mimeType = "application/json";`,
		`const pattern = /"\/api\/regex-only"/;`,
	}, "\n")

	got := sourceMapAPILiterals(content, "src/api.ts")
	byRaw := make(map[string]base.Request, len(got))
	for _, req := range got {
		byRaw[req.Raw] = req
		if req.Source != "sourcemap:content" || req.Attribute != "api-literal" || req.Tag != "src/api.ts" {
			t.Errorf("literal provenance missing: %+v", req)
		}
		if req.Confidence != "template" && req.Confidence != "clue" {
			t.Errorf("standalone API literal should remain a non-requested clue: %+v", req)
		}
		if req.Attribute == "api-literal" && req.Evidence != "literal" {
			t.Errorf("standalone API literal should preserve literal evidence: %+v", req)
		}
	}
	for _, raw := range []string{"/api/users", "/v2/orders", "/v1/orders/", "/api/escaped", "/api/files/:fileID"} {
		if _, ok := byRaw[raw]; !ok {
			t.Errorf("missing API literal %q in %+v", raw, got)
		}
	}
	if req := byRaw["/api/users/{id}?page={page}"]; req.Confidence != "template" {
		t.Errorf("dynamic route should be retained as an emit-only template: %+v", req)
	}
	for _, raw := range []string{
		"/api/comment-only", "/api/", "/v1/", "/apiary/users", "/about/team",
		"/api/regex-only",
	} {
		if _, ok := byRaw[raw]; ok {
			t.Errorf("unexpected API literal %q in %+v", raw, got)
		}
	}
}

func TestSourceMapMethodsAndNamedTemplates(t *testing.T) {
	content := "api.get(`/api/widgets/${id}`); api.post<Result<X>>(`/api/widgets/${id}`, {name: value}); api.delete(`/api/widgets/${id}`);"
	reqs := sourceMapAPILiterals(content, "api.ts")
	methods := map[string]bool{}
	for _, req := range reqs {
		if req.Raw != "/api/widgets/{id}" || req.Attribute != "api-call" {
			t.Fatalf("lost method/template evidence: %+v", req)
		}
		methods[req.Method] = true
	}
	if len(methods) != 3 || !methods["GET"] || !methods["POST"] || !methods["DELETE"] {
		t.Fatalf("lost same-path methods: %+v", reqs)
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
