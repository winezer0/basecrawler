package parse

import (
	"testing"

	"github.com/winezer0/basecrawler/base"
)

func TestFromHTMLViteWindowsFSImportsAddAliases(t *testing.T) {
	const body = `<html><body><script type="module">
import("/@fs/C:/ISEC/Deving/crawlers/testweb/apps/sveltekit/.svelte-kit/generated/client/app.js");
import("/@fs/C:/ISEC/Deving/crawlers/testweb/node_modules/@sveltejs/kit/src/runtime/client/entry.js?v=437be9e7");
</script></body></html>`
	requests := FromHTML(parseHTML(t, body), DefaultOptions())
	byURL := make(map[string]Request, len(requests))
	for _, request := range requests {
		byURL[request.Raw] = request
	}

	for _, raw := range []string{
		"/@fs/C:/ISEC/Deving/crawlers/testweb/apps/sveltekit/.svelte-kit/generated/client/app.js",
		"/@fs/C:/ISEC/Deving/crawlers/testweb/node_modules/@sveltejs/kit/src/runtime/client/entry.js?v=437be9e7",
	} {
		if _, ok := byURL[raw]; !ok {
			t.Errorf("canonical Vite resource URL was lost: %q", raw)
		}
	}
	for _, raw := range []string{
		"/ISEC/Deving/crawlers/testweb/apps/sveltekit/.svelte-kit/generated/client/app.js",
		"/ISEC/Deving/crawlers/testweb/node_modules/@sveltejs/kit/src/runtime/client/entry.js",
	} {
		request, ok := byURL[raw]
		if !ok {
			t.Errorf("Vite filesystem URL alias was not extracted: %q", raw)
			continue
		}
		if request.Source != "vite-fs-alias" || request.Evidence != "vite-fs-path-alias" || request.Kind != "chunk" {
			t.Errorf("alias provenance = %+v", request)
		}
	}
}

func TestFromJSRegexExtractsViteWindowsModulesWithoutBroadeningPathRegex(t *testing.T) {
	const source = `import("/@fs/C:/workspace/node_modules/@scope/pkg/client.mjs?v=1"); const unrelated = "/foo:bar@baz";`
	requests := FromJS(source, Options{})
	byURL := make(map[string]struct{}, len(requests))
	for _, request := range requests {
		byURL[request.Raw] = struct{}{}
	}
	for _, raw := range []string{
		"/@fs/C:/workspace/node_modules/@scope/pkg/client.mjs?v=1",
		"/workspace/node_modules/@scope/pkg/client.mjs",
	} {
		if _, ok := byURL[raw]; !ok {
			t.Errorf("missing Vite filesystem candidate %q in %v", raw, requests)
		}
	}
	if _, ok := byURL["/foo:bar@baz"]; ok {
		t.Errorf("ordinary path containing colon and @ was extracted: %v", requests)
	}
}

func TestViteWindowsFSAliasDropsOnlyVersionParameter(t *testing.T) {
	request := Request{
		Raw:      "https://dev.example/@fs/D:/workspace/node_modules/pkg/client.mjs?lang=zh&v=437be9e7",
		Method:   "GET",
		Source:   "js-ast:treesitter",
		Evidence: "module-load",
		Kind:     "chunk",
		Params:   []string{"lang", "v", "V"},
		ParamValues: []base.ParamValue{
			{Name: "lang", Values: []string{"zh"}},
			{Name: "v", Values: []string{"437be9e7"}},
			{Name: "V", Values: []string{"preserve-case-sensitive-query"}},
		},
	}
	got := withViteFSPathAliases([]Request{request})
	if len(got) != 2 {
		t.Fatalf("got %d candidates, want canonical URL and one alias: %+v", len(got), got)
	}
	alias := got[1]
	if alias.Raw != "https://dev.example/workspace/node_modules/pkg/client.mjs?lang=zh" {
		t.Fatalf("alias URL = %q", alias.Raw)
	}
	if len(alias.Params) != 2 || alias.Params[0] != "lang" || alias.Params[1] != "V" {
		t.Errorf("alias params = %v, want [lang V]", alias.Params)
	}
	if len(alias.ParamValues) != 2 || alias.ParamValues[0].Name != "lang" || alias.ParamValues[1].Name != "V" {
		t.Errorf("alias param values = %+v, want lang and V", alias.ParamValues)
	}
	if request.Raw != "https://dev.example/@fs/D:/workspace/node_modules/pkg/client.mjs?lang=zh&v=437be9e7" {
		t.Fatal("the canonical source request was modified")
	}
}

func TestViteWindowsFSAliasDoesNotExpandUnrelatedRequests(t *testing.T) {
	requests := []Request{
		{Raw: "/@fs/C:/workspace/src/style.css", Source: "js", Method: "GET"},
		{Raw: "/@fs//workspace/node_modules/pkg/client.js", Source: "js", Method: "GET"},
		{Raw: "/@fs/C:/workspace/node_modules/pkg/client.js", Source: "form", Method: "GET"},
		{Raw: "/workspace/node_modules/pkg/client.js", Source: "js", Method: "GET"},
	}
	got := withViteFSPathAliases(requests)
	if len(got) != len(requests) {
		t.Fatalf("unrelated requests generated aliases: got %d, want %d", len(got), len(requests))
	}
}

func TestViteWindowsFSAliasDedupPreservesDistinctRequestHeaders(t *testing.T) {
	requests := []Request{
		{Raw: "/@fs/C:/workspace/pkg/client.js?v=1", Method: "GET", Source: "js-ast:treesitter", Evidence: "module-load", Kind: "chunk", Headers: map[string]string{"X-Mode": "one"}},
		{Raw: "/@fs/C:/workspace/pkg/client.js?v=2", Method: "GET", Source: "js-ast:treesitter", Evidence: "module-load", Kind: "chunk", Headers: map[string]string{"X-Mode": "two"}},
		{Raw: "/@fs/C:/workspace/pkg/client.js?v=3", Method: "GET", Source: "js-ast:treesitter", Evidence: "module-load", Kind: "chunk", Headers: map[string]string{"X-Mode": "one"}},
	}
	got := withViteFSPathAliases(requests)
	if len(got) != 5 {
		t.Fatalf("got %d candidates, want three canonical URLs and two header-distinct aliases", len(got))
	}
	if got[3].Headers["X-Mode"] != "one" || got[4].Headers["X-Mode"] != "two" {
		t.Errorf("alias headers were not preserved: %+v", got[3:])
	}
}
