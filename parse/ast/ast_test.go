package ast_test

import (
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
		if req.Raw == "/api/orders" && req.Method == "POST" && req.Source == "js-ast" {
			return
		}
	}
	t.Fatalf("AST adapter was not used or lost request metadata: %+v", reqs)
}
