// Package jsast connects the internal JavaScript parsers to basecrawler request types.
package jsast

import (
	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsext"
	"github.com/winezer0/basecrawler/internal/jsext/goja"
	"github.com/winezer0/basecrawler/internal/jsext/treesitter"
)

var autoChain = []jsext.Engine{goja.Extract, treesitter.Extract}

// Auto parses JavaScript with Goja first and tree-sitter as a fallback.
func Auto(src string) ([]base.Request, bool) {
	return extract([]byte(src), autoChain)
}

// Adapt turns a sequence of jsext engines into a parse.Options.JSExtract callback.
func Adapt(chain []jsext.Engine) func(string) ([]base.Request, bool) {
	if len(chain) == 0 {
		return nil
	}
	engines := append([]jsext.Engine(nil), chain...)
	return func(src string) ([]base.Request, bool) {
		return extract([]byte(src), engines)
	}
}

func extract(src []byte, chain []jsext.Engine) ([]base.Request, bool) {
	for i, engine := range chain {
		reqs, err := engine(src)
		if err != nil {
			continue
		}
		if len(reqs) == 0 && i < len(chain)-1 {
			continue
		}
		return toRequests(reqs), true
	}
	return nil, false
}

func toRequests(reqs []jsext.Request) []base.Request {
	out := make([]base.Request, 0, len(reqs))
	for _, req := range reqs {
		params := append([]string(nil), req.QueryParams...)
		for _, bodyParam := range req.BodyParams {
			duplicate := false
			for _, param := range params {
				if param == bodyParam {
					duplicate = true
					break
				}
			}
			if !duplicate {
				params = append(params, bodyParam)
			}
		}
		out = append(out, base.Request{
			Raw:        req.URL,
			Method:     req.Method,
			Source:     "js-ast",
			Confidence: req.Confidence,
			Params:     params,
		})
	}
	return out
}
