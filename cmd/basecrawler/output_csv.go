package main

import (
	"encoding/json"
	"strconv"

	"github.com/winezer0/basecrawler"
)

func csvResultHeader() []string {
	return []string{
		"url", "method", "source", "attribute", "tag", "depth", "status",
		"content_type", "referer", "confidence", "kind", "params",
		"param_values", "raw",
		"json_body_params", "api_base_url", "api_base_evidence", "original_url",
		"headers", "evidence", "error",
	}
}

// csvResultRecord maps every public Result field to a stable CSV column.
// Composite fields use JSON values so CSV remains lossless without inventing
// a second escaping format for parameter names, values, or curl commands.
func csvResultRecord(r basecrawler.Result) ([]string, error) {
	params, err := json.Marshal(r.Params)
	if err != nil {
		return nil, err
	}
	paramValues, err := json.Marshal(r.ParamValues)
	if err != nil {
		return nil, err
	}
	bodyParams, err := json.Marshal(r.JSONBodyParams)
	if err != nil {
		return nil, err
	}
	headers, err := json.Marshal(r.Headers)
	if err != nil {
		return nil, err
	}
	return []string{
		r.URL,
		r.Method,
		r.Source,
		r.Attribute,
		r.Tag,
		strconv.Itoa(r.Depth),
		strconv.Itoa(r.StatusCode),
		r.ContentType,
		r.Referer,
		r.Confidence,
		r.Kind,
		string(params),
		string(paramValues),
		r.Raw,
		string(bodyParams), r.APIBaseURL, r.APIBaseEvidence, r.OriginalURL,
		string(headers), r.Evidence, r.Error,
	}, nil
}
