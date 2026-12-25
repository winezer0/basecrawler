package crawler

import (
	"errors"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsast"
	"github.com/winezer0/basecrawler/internal/jsext/goja"
	"github.com/winezer0/basecrawler/parse"
)

// JSEngine selects the static JavaScript parser used by the crawler.
type JSEngine string

const (
	// JSEngineRegex extracts candidates with regular expressions only.
	JSEngineRegex JSEngine = "regex"
	// JSEngineAuto uses the Goja static analyzer with bounded module lowering.
	JSEngineAuto JSEngine = "auto"
	// JSEngineGoja forces the Goja parser.
	JSEngineGoja JSEngine = "goja"
)

// engineChain returns parser engines in priority order. An empty chain means regex-only.
func engineChain(name JSEngine) []jsast.Engine {
	switch name {
	case JSEngineRegex:
		return nil
	default:
		return []jsast.Engine{{Name: "goja", Parse: goja.Extract}}
	}

}

// adaptEngine converts jsext parsers into the crawler's base.Request adapter.
func adaptEngine(chain []jsast.Engine) func(string) ([]base.Request, bool) {
	return adaptEngineReporting(chain, nil)
}

func adaptEngineReporting(chain []jsast.Engine, onError func(error)) func(string) ([]base.Request, bool) {
	return jsast.AdaptReporting(chain, onError)
}

// parseOptions keeps static-parser resource stops in the crawl completion evidence.
func (c *Crawler) parseOptions(source string) parse.Options {
	return c.opts.parseOptionsReporting(c.limits, func(err error) { c.noteJSParserError(source, err) })
}

func (c *Crawler) noteJSParserError(source string, err error) {
	var problem *goja.AnalysisError
	if !errors.As(err, &problem) {
		return
	}
	code := "js_parser_incomplete"
	if problem.Kind == "source_limit" {
		code = "js_parser_source_limit"
	}
	c.noteCompletion(code, 1)
	if source != "" {
		c.emitError(source, err)
	}
}
