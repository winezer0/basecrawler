// Package jsast connects the internal JavaScript parsers to basecrawler request types.
package jsast

import (
	"encoding/json"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsext"
	"github.com/winezer0/basecrawler/internal/jsext/goja"
	"github.com/winezer0/basecrawler/internal/jsext/treesitter"
)

// Engine names the parser used for an extraction attempt.
type Engine struct {
	Name  string
	Parse jsext.Engine
}

var autoChain = []Engine{
	{Name: "goja", Parse: goja.Extract},
	{Name: "treesitter", Parse: treesitter.Extract},
}

// Auto combines Goja and tree-sitter findings. Each engine sees different
// syntax and compiler output, so a successful parse by one must not hide
// additional request evidence found by the other.
func Auto(src string) ([]base.Request, bool) {
	var out []base.Request
	parsed := false
	requests, ranges, err := goja.ExtractWithConstraints([]byte(src))
	if err == nil {
		parsed = true
		out = append(out, toRequests(requests, "js-ast:goja")...)
	}
	requests, err = treesitter.ExtractWithConstraints([]byte(src), ranges)
	if err == nil {
		parsed = true
		out = append(out, toRequests(requests, "js-ast:treesitter")...)
	}
	return dedupRequests(out), parsed
}

func dedupRequests(requests []base.Request) []base.Request {
	seen := make(map[string]int, len(requests))
	out := make([]base.Request, 0, len(requests))
	for _, request := range requests {
		headerKey, _ := json.Marshal(request.Headers)
		key := request.Method + "\x00" + request.Raw + "\x00" + request.Kind + "\x00" + string(headerKey)
		if index, exists := seen[key]; exists {
			if out[index].Conditional && !request.Conditional {
				out[index] = request
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, request)
	}
	return out
}

// Adapt turns named engines into a parse.Options.JSExtract callback and keeps
// their names in the js-ast:<engine> request source.
func Adapt(chain []Engine) func(string) ([]base.Request, bool) {
	if len(chain) == 0 {
		return nil
	}
	engines := append([]Engine(nil), chain...)
	return func(src string) ([]base.Request, bool) {
		return extract([]byte(src), engines, "js-ast")
	}
}

func extract(src []byte, chain []Engine, sourcePrefix string) ([]base.Request, bool) {
	for i, engine := range chain {
		reqs, err := engine.Parse(src)
		if err != nil {
			continue
		}
		if len(reqs) == 0 && i < len(chain)-1 {
			continue
		}
		source := engine.Name
		if source == "" {
			source = "unknown"
		}
		if sourcePrefix != "" {
			source = sourcePrefix + ":" + source
		}
		return toRequests(reqs, source), true
	}
	return nil, false
}

func toRequests(reqs []jsext.Request, source string) []base.Request {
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
			Raw:            req.URL,
			Method:         req.Method,
			Kind:           req.Kind,
			Evidence:       req.Evidence,
			Conditional:    req.Conditional,
			Source:         source,
			Confidence:     req.Confidence,
			Params:         params,
			JSONBodyParams: append([]string(nil), req.JSONBodyParams...),
			Headers:        cloneHeaders(req.Headers),
		})
	}
	return out
}

func cloneHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	cloned := make(map[string]string, len(headers))
	for name, value := range headers {
		cloned[name] = value
	}
	return cloned
}
