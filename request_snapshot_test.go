package basecrawler

import (
	"encoding/json"
	"github.com/winezer0/basecrawler/base"
	engine "github.com/winezer0/basecrawler/internal/crawler"
	"reflect"
	"testing"
)

func TestDefaultResultJSONCompatibility(t *testing.T) {
	data, err := json.Marshal(resultFromEngine(engine.Result{URL: "https://example.test/", Method: "GET", StatusCode: 200, ContentType: "text/html"}))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"url":"https://example.test/","method":"GET","depth":0,"status":200,"content_type":"text/html"}`
	if string(data) != want {
		t.Fatalf("default result format changed: %s", data)
	}
}

func TestResultConversionFieldCoverage(t *testing.T) {
	input := engine.Result{}
	v := reflect.ValueOf(&input).Elem()
	for i := 0; i < v.NumField(); i++ {
		field := v.Field(i)
		switch field.Kind() {
		case reflect.String:
			field.SetString(v.Type().Field(i).Name)
		case reflect.Int:
			field.SetInt(7)
		case reflect.Bool:
			field.SetBool(true)
		}
	}
	out := reflect.ValueOf(resultFromEngine(input))
	for i := 0; i < v.NumField(); i++ {
		name := v.Type().Field(i).Name
		// Redirect input identity is reported in Completion.Requests, not Result.
		if name == "RequestedURL" {
			continue
		}
		field := out.FieldByName(name)
		if !field.IsValid() || !reflect.DeepEqual(field.Interface(), v.Field(i).Interface()) {
			t.Errorf("conversion omitted or changed %s", name)
		}
	}
}

func TestRequestPayloadSnapshotIsolation(t *testing.T) {
	body := "payload"
	headers := map[string]string{"X-Test": "original"}
	values := []base.ParamValue{{Values: []string{"original"}}}
	h, b, v := snapshotRequestPayload(headers, &body, values)
	h["X-Test"] = "changed"
	*b = "changed"
	v[0].Values[0] = "changed"
	if headers["X-Test"] != "original" || body != "payload" || values[0].Values[0] != "original" {
		t.Fatal("snapshot aliases input")
	}
	h, b, v = snapshotRequestPayload(nil, nil, nil)
	if h != nil || b != nil || v != nil {
		t.Fatal("nil contract changed")
	}
}

func TestStaticBodySurvivesPublicResultAndDiscovery(t *testing.T) {
	static := `{"query":"blue"}`
	out := resultFromEngine(engine.Result{URL: "https://example.test/submit", Method: "POST", StaticRequestBody: &static, Evidence: "request-call"})
	discovery := discoveryFromResult(out)
	static = "changed"
	if out.StaticRequestBody == nil || discovery.StaticRequestBody == nil || *out.StaticRequestBody != `{"query":"blue"}` || *discovery.StaticRequestBody != `{"query":"blue"}` || out.RequestBody != nil || discovery.RequestBody != nil {
		t.Fatal("static contract dropped, aliased or promoted to observed body")
	}
	*out.StaticRequestBody = "result changed"
	if *discovery.StaticRequestBody != `{"query":"blue"}` {
		t.Fatal("discovery aliases result")
	}
}
