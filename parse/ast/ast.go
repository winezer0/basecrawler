// Package ast provides a ready-to-use AST adapter for parse.Options.JSExtract.
package ast

import (
	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsast"
)

// Auto tries Goja and then tree-sitter without executing the input source.
// Assign it to parse.Options.JSExtract when using parse.JSModeAST.
// Returned requests identify the selected engine in Request.Source.
func Auto(src string) ([]base.Request, bool) {
	return jsast.Auto(src)
}
