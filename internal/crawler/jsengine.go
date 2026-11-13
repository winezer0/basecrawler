package crawler

import (
	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsast"
	"github.com/winezer0/basecrawler/internal/jsext"
	"github.com/winezer0/basecrawler/internal/jsext/goja"
	"github.com/winezer0/basecrawler/internal/jsext/treesitter"
)

// JSEngine selects the static JavaScript parser used by the crawler.
type JSEngine string

const (
	// JSEngineRegex extracts candidates with regular expressions only.
	JSEngineRegex JSEngine = "regex"
	// JSEngineAuto tries Goja, then tree-sitter, and falls back to regex in the caller.
	JSEngineAuto JSEngine = "auto"
	// JSEngineGoja forces the Goja parser.
	JSEngineGoja JSEngine = "goja"
	// JSEngineTreesitter forces the tree-sitter parser.
	JSEngineTreesitter JSEngine = "treesitter"
)

// engineChain returns parser engines in priority order. An empty chain means regex-only.
func engineChain(name JSEngine) []jsext.Engine {
	switch name {
	case JSEngineGoja:
		return []jsext.Engine{goja.Extract}
	case JSEngineTreesitter:
		return []jsext.Engine{treesitter.Extract}
	case JSEngineRegex:
		return nil
	default:
		return []jsext.Engine{goja.Extract, treesitter.Extract}
	}
}

// adaptEngine converts jsext parsers into the crawler's base.Request adapter.
func adaptEngine(chain []jsext.Engine) func(string) ([]base.Request, bool) {
	return jsast.Adapt(chain)
}
