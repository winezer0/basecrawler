package crawler

import (
	"net/url"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/crawlpolicy"
)

// followConditionalNavigation admits a concrete same-origin page reference,
// without asserting that its containing branch or interaction was executed.
// Unknown calls, parameters, protocols and request contracts remain clues.
func followConditionalNavigation(r base.Request, baseURL *url.URL) bool {
	if !r.Conditional || r.Confidence != "clue" || r.Evidence != "navigation-call" ||
		!strings.HasPrefix(r.Source, "js-ast:") || r.Kind != "route" || r.Method != "GET" ||
		baseURL == nil || len(r.Headers) != 0 || r.RequestBody != nil || r.StaticRequestBody != nil ||
		len(r.Params) != 0 || len(r.JSONBodyParams) != 0 || len(r.ParamValues) != 0 {
		return false
	}
	u, err := url.Parse(r.Raw)
	if err != nil || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || !strings.HasPrefix(u.Path, "/") ||
		strings.ContainsAny(u.Path, "\\{}*\x00\r\n") || strings.Contains(u.Path, "EXPR") ||
		crawlpolicy.HasRouteParam(u.Path) || crawlpolicy.NoisyJSPath(r.Raw) {
		return false
	}
	if u.Host != "" && u.Scheme == "" { // Protocol-relative targets have uncertain origin.
		return false
	}
	u = baseURL.ResolveReference(u)
	return (u.Scheme == "http" || u.Scheme == "https") &&
		strings.EqualFold(u.Scheme, baseURL.Scheme) && strings.EqualFold(u.Host, baseURL.Host)
}
