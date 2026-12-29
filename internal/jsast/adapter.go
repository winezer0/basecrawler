// Package jsast connects the internal JavaScript parsers to basecrawler request types.
package jsast

import (
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsext"
	"github.com/winezer0/basecrawler/internal/jsext/goja"
)

// Engine names the parser used for an extraction attempt.
type Engine struct {
	Name  string
	Parse jsext.Engine
}

var autoChain = []Engine{
	{Name: "goja", Parse: goja.Extract},
}

// Auto extracts requests through the Goja static-analysis engine.
func Auto(src string) ([]base.Request, bool) { return Adapt(autoChain)(src) }

// AutoWithConditionalCalls retains Goja's static conditional evidence.
func AutoWithConditionalCalls(src string) ([]base.Request, bool) {
	return AutoWithConditionalCallsReporting(src, nil)
}

// AutoWithConditionalCallsReporting preserves discoveries and reports incomplete analysis.
func AutoWithConditionalCallsReporting(src string, onError func(error)) ([]base.Request, bool) {
	return AdaptReporting(autoChain, onError)(src)
}

func dedupRequests(requests []base.Request) []base.Request {
	out := make([]base.Request, 0, len(requests))
	for _, request := range requests {
		merged := false
		for index := range out {
			current := out[index]
			if current.Raw != request.Raw || current.Method != request.Method || current.Kind != request.Kind ||
				current.Evidence != request.Evidence || current.Confidence != request.Confidence {
				continue
			}
			if requestContractSubset(current, request) {
				// Keep the first engine as the reported source while enriching its
				// request contract with fields recovered by a later parser.
				request.Source = current.Source
				request.Conditional = request.Conditional && current.Conditional
				out[index] = request
				merged = true
				break
			}
			if requestContractSubset(request, current) {
				out[index].Conditional = out[index].Conditional && request.Conditional
				merged = true
				break
			}
		}
		if !merged {
			out = append(out, request)
		}
	}
	return out
}

func requestContractSubset(a, b base.Request) bool {
	if a.StaticRequestBody != nil && (b.StaticRequestBody == nil || *a.StaticRequestBody != *b.StaticRequestBody) {
		return false
	}
	if !stringSetSubset(a.Params, b.Params) || !stringSetSubset(a.JSONBodyParams, b.JSONBodyParams) || len(a.Headers) > len(b.Headers) {
		return false
	}
	for name, value := range a.Headers {
		matched := false
		for otherName, otherValue := range b.Headers {
			if strings.EqualFold(name, otherName) {
				if value != otherValue {
					return false
				}
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func stringSetSubset(a, b []string) bool {
	for _, value := range a {
		found := false
		for _, other := range b {
			if value == other {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// Adapt turns named engines into a parse.Options.JSExtract callback and keeps
// their names in the js-ast:<engine> request source.
func Adapt(chain []Engine) func(string) ([]base.Request, bool) {
	return AdaptReporting(chain, nil)
}

// AdaptReporting reports failed attempts without hiding successful fallback results.
func AdaptReporting(chain []Engine, onError func(error)) func(string) ([]base.Request, bool) {
	if len(chain) == 0 {
		return nil
	}
	engines := append([]Engine(nil), chain...)
	return func(src string) ([]base.Request, bool) {
		return extract([]byte(src), engines, "js-ast", onError)
	}
}

func extract(src []byte, chain []Engine, sourcePrefix string, onError func(error)) ([]base.Request, bool) {
	for i, engine := range chain {
		reqs, err := engine.Parse(src)
		if err != nil {
			if onError != nil {
				onError(err)
			}
			if len(reqs) == 0 {
				continue
			}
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
			Raw:               req.URL,
			Method:            req.Method,
			Kind:              req.Kind,
			Evidence:          req.Evidence,
			Conditional:       req.Conditional,
			Source:            source,
			Confidence:        req.Confidence,
			Params:            params,
			JSONBodyParams:    append([]string(nil), req.JSONBodyParams...),
			StaticRequestBody: cloneString(req.StaticRequestBody),
			Headers:           cloneHeaders(req.Headers),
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

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}
