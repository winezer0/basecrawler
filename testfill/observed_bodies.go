package testfill

import (
	"encoding/json"
	"mime"
	"net/url"
	"strings"

	"github.com/winezer0/basecrawler"
)

// An executed body can resolve incomplete static evidence, but never a
// different URL, method, explicit header, or additional declared field.
func preferObservedBodies(rows []basecrawler.Result) []basecrawler.Result {
	var out []basecrawler.Result
	for _, candidate := range rows {
		covered := false
		if candidate.RequestBody == nil && (strings.HasPrefix(candidate.Source, "js-ast:") || strings.HasPrefix(candidate.Source, "js-context:")) {
			for _, observed := range rows {
				if observed.Evidence != "executed-request-call" || observed.RequestBody == nil ||
					candidate.URL != observed.URL || !strings.EqualFold(candidate.Method, observed.Method) {
					continue
				}
				if staticBodyCovered(candidate, observed) {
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

func staticBodyCovered(candidate, observed basecrawler.Result) bool {
	headers := make(map[string]string, len(observed.Headers))
	for k, v := range observed.Headers {
		key := strings.ToLower(k)
		if previous, ok := headers[key]; ok && previous != v {
			return false
		}
		headers[key] = v
	}
	for k, v := range candidate.Headers {
		if actual, ok := headers[strings.ToLower(k)]; !ok || actual != v {
			return false
		}
	}
	query := map[string][]string{}
	if u, err := url.Parse(observed.URL); err == nil {
		query = u.Query()
	}
	jsonFields := map[string]json.RawMessage{}
	bodyFields := map[string]bool{}
	mediaType, _, _ := mime.ParseMediaType(headers["content-type"])
	switch mediaType {
	case "application/json":
		if json.Unmarshal([]byte(*observed.RequestBody), &jsonFields) != nil {
			jsonFields = nil
		}
		for k := range jsonFields {
			bodyFields[k] = true
		}
	case "application/x-www-form-urlencoded":
		if fields, err := url.ParseQuery(*observed.RequestBody); err == nil {
			for k := range fields {
				bodyFields[k] = true
			}
		}
	}
	for _, k := range candidate.JSONBodyParams {
		if _, ok := jsonFields[k]; !ok {
			return false
		}
	}
	for _, k := range candidate.Params {
		_, inQuery := query[k]
		if !bodyFields[k] && !inQuery {
			return false
		}
	}
	return true
}
