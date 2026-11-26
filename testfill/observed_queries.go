package testfill

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/winezer0/basecrawler"
)

// preferExecutedQueries drops only query templates already instantiated by a
// successful runtime GET. Other paths, methods, literal values and query shapes
// remain independent inputs. Body/form contracts must not be inferred from GET.
func preferExecutedQueries(rows []basecrawler.Result) []basecrawler.Result {
	var out []basecrawler.Result
	for _, candidate := range rows {
		covered := false
		if candidate.Confidence == "template" && len(candidate.Params) == 0 &&
			len(candidate.JSONBodyParams) == 0 && len(candidate.ParamValues) == 0 && candidate.RequestBody == nil {
			for _, observed := range rows {
				if observed.Evidence == "executed-request-call" && observed.StatusCode >= 200 && observed.StatusCode < 300 &&
					strings.EqualFold(candidate.Method, "GET") && strings.EqualFold(observed.Method, "GET") &&
					queryInstance(candidate.URL, observed.URL) {
					covered = true
					break
				}
			}
		}
		if !covered {
			out = append(out, candidate)
		}
	}
	return out
}

func queryInstance(template, concrete string) bool {
	t, err := url.Parse(template)
	if err != nil {
		return false
	}
	c, err := url.Parse(concrete)
	if err != nil || !strings.EqualFold(t.Scheme, c.Scheme) || !strings.EqualFold(t.Host, c.Host) ||
		t.EscapedPath() != c.EscapedPath() || endpointSlot.MatchString(t.Path) {
		return false
	}
	tq, err := url.ParseQuery(t.RawQuery)
	if err != nil {
		return false
	}
	cq, err := url.ParseQuery(c.RawQuery)
	if err != nil || len(tq) != len(cq) {
		return false
	}
	hasSlot := false
	for key, values := range tq {
		actual, ok := cq[key]
		if !ok || len(values) != len(actual) {
			return false
		}
		for i, value := range values {
			indices := endpointSlot.FindAllStringIndex(value, -1)
			var pattern strings.Builder
			pattern.WriteString("^")
			last := 0
			for _, index := range indices {
				hasSlot = true
				pattern.WriteString(regexp.QuoteMeta(value[last:index[0]]))
				pattern.WriteString(".+")
				last = index[1]
			}
			pattern.WriteString(regexp.QuoteMeta(value[last:]))
			pattern.WriteString("$")
			if endpointSlot.MatchString(actual[i]) || !regexp.MustCompile(pattern.String()).MatchString(actual[i]) {
				return false
			}
		}
	}
	return hasSlot
}
