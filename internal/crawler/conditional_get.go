package crawler

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/http/httpguts"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/crawlpolicy"
	"github.com/winezer0/basecrawler/safety"
)

const conditionalGETProbeSource = "conditional-get-probe"

func newConditionalGETSafety(opts *Options) (*safety.Safety, error) {
	if !opts.ProbeConditionalGET {
		return nil, nil
	}
	if opts.MaxConditionalGETProbes <= 0 {
		return nil, fmt.Errorf("conditional GET probe budget must be positive")
	}
	// Existing safety rules cover logout, password changes and destructive
	// actions. Speculative reads additionally reject common write-like actions.
	return safety.NewSafetyWithActions(true, nil, nil, []string{
		`(?:^|[/._?&=\-])(create|update|save|submit|set|reset|execute|exec|publish|enable|disable|activate|deactivate|confirm|cancel|approve|reject|pay|purchase|checkout)(?:$|[/._?&=\-])`,
	})
}

func (c *Crawler) conditionalProbeURLAllowed(u *url.URL, params []string) bool {
	if c.conditionalGETSafety == nil || u == nil || u.User != nil || u.Opaque != "" ||
		u.Fragment != "" || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		!completeCandidateText(u.String()) || crawlpolicy.HasRouteParam(u.Path) ||
		crawlpolicy.NoisyJSPath(u.String()) {
		return false
	}
	if _, ok := c.frontier.Resolve(u.String(), nil); !ok {
		return false
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return false
	}
	for _, name := range params {
		if _, ok := query[name]; !ok {
			return false // Never synthesize missing query values.
		}
	}
	decoded, err := url.QueryUnescape(u.String())
	if err != nil {
		return false
	}
	for i := 0; i < 3; i++ {
		next, err := url.PathUnescape(decoded)
		if err != nil {
			return false
		}
		if next == decoded {
			break
		}
		decoded = next
	}
	blocked, _ := c.conditionalGETSafety.SkipRequest(http.MethodGet, decoded, params)
	return !blocked && !c.conditionalGETSafety.SkipAction(decoded, params)
}

func (c *Crawler) conditionalGETProbe(r base.Request, baseURL *url.URL, depth int, referer string) (task, bool) {
	if !c.opts.ProbeConditionalGET || !r.Conditional || r.Method != http.MethodGet ||
		r.Evidence != "request-call" || r.Confidence != "clue" || r.Kind != "" ||
		r.RequestBody != nil || r.StaticRequestBody != nil || len(r.JSONBodyParams) > 0 {
		return task{}, false
	}
	for name, value := range r.Headers {
		// A literal wildcard is normal in Accept headers, not a URL template.
		if !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) ||
			strings.ContainsAny(value, "{}") || strings.Contains(value, "EXPR") || strings.Contains(value, "undefined") {
			return task{}, false
		}
	}
	raw, err := url.Parse(r.Raw)
	if err != nil || raw.User != nil || raw.Fragment != "" || raw.Opaque != "" || !completeCandidateText(r.Raw) {
		return task{}, false
	}
	u, ok := c.frontier.Resolve(r.Raw, baseURL)
	if !ok || !c.conditionalProbeURLAllowed(u, r.Params) {
		return task{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conditionalGETProbes >= c.opts.MaxConditionalGETProbes {
		c.noteCompletion("conditional_get_probe_limit", 1)
		return task{}, false
	}
	u, ok = c.frontier.Push(u.String(), nil)
	if !ok {
		return task{}, false
	}
	c.conditionalGETProbes++
	// A probe response is not proof that the original branch was executed.
	// Keep the original clue, and use a distinct source/evidence for this GET.
	return task{
		url: u, method: http.MethodGet, depth: depth, referer: referer,
		source: conditionalGETProbeSource, evidence: conditionalGETProbeSource,
		conditional: true, conditionalProbeChain: true,
		headers: r.Headers, params: r.Params, attribute: r.Attribute, tag: r.Tag,
	}, true
}
