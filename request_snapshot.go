package basecrawler

import (
	"github.com/winezer0/basecrawler/base"
	"maps"
)

// snapshotRequestPayload detaches mutable request data at public callback boundaries.
func snapshotRequestPayload(headers map[string]string, body *string, values []base.ParamValue) (map[string]string, *string, []base.ParamValue) {
	var copiedBody *string
	if body != nil {
		value := *body
		copiedBody = &value
	}
	copiedValues := append([]base.ParamValue(nil), values...)
	for i := range copiedValues {
		copiedValues[i].Values = append([]string(nil), values[i].Values...)
	}
	return maps.Clone(headers), copiedBody, copiedValues
}
