package ast_test

import (
	"strings"
	"testing"

	"github.com/winezer0/basecrawler/parse"
	"github.com/winezer0/basecrawler/parse/ast"
)

func TestAutoCanBeInjectedIntoParse(t *testing.T) {
	options := parse.DefaultOptions()
	options.JSMode = parse.JSModeAST
	options.JSExtract = ast.Auto

	reqs := parse.ParseJS([]byte(`axios.post("/api/orders", {page: 1})`), options)
	for _, req := range reqs {
		if req.Raw == "/api/orders" && req.Method == "POST" && req.Source == "js-ast:goja" && req.Evidence == "request-call" {
			return
		}
	}
	t.Fatalf("AST adapter was not used or lost request metadata: %+v", reqs)
}

func TestAutoLabelsTreeSitterFallback(t *testing.T) {
	const src = `import{a}from"./chunks/runtime.js";
export{a}from"./chunks/shared.js";
fetch("/v1/users");
export{a};`

	reqs, ok := ast.Auto(src)
	if !ok {
		t.Fatal("tree-sitter should parse the ESM input after Goja rejects it")
	}
	for _, req := range reqs {
		if strings.Contains(req.Raw, "/v1/users") {
			if req.Source != "js-ast:treesitter" {
				t.Fatalf("ESM request source = %q, want js-ast:treesitter", req.Source)
			}
			if req.Evidence != "request-call" {
				t.Fatalf("ESM request evidence = %q, want request-call", req.Evidence)
			}
			return
		}
	}
	t.Fatalf("tree-sitter did not recover the ESM request: %+v", reqs)
}
