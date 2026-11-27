package basecrawler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"testing"
	"time"

	"github.com/winezer0/basecrawler/base"
	engine "github.com/winezer0/basecrawler/internal/crawler"
)

func TestDefaultOptionsMatchEngineDefaults(t *testing.T) {
	got := toEngineOptions(DefaultOptions())
	want := engine.DefaultOptions()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("public defaults diverged from engine defaults")
	}
}

func TestOptionsConversionCoversEveryField(t *testing.T) {
	options := optionSentinels()
	converted := toEngineOptions(options)

	publicType := reflect.TypeOf(*options)
	engineValue := reflect.ValueOf(converted).Elem()
	adapterOnlyFields := map[string]bool{"OnDiscoveryEvent": true}
	if publicType.NumField()-len(adapterOnlyFields) != engineValue.NumField() {
		t.Fatalf("public Options has %d fields; engine Options has %d", publicType.NumField(), engineValue.NumField())
	}

	publicValue := reflect.ValueOf(options).Elem()
	for i := 0; i < publicType.NumField(); i++ {
		name := publicType.Field(i).Name
		if adapterOnlyFields[name] {
			continue
		}
		source := publicValue.Field(i)
		target := engineValue.FieldByName(name)
		if !target.IsValid() {
			t.Fatalf("engine Options is missing public field %s", name)
		}
		if source.Kind() == reflect.Func {
			continue
		}
		expected := source
		if expected.Type() != target.Type() {
			if !expected.Type().ConvertibleTo(target.Type()) {
				t.Fatalf("cannot convert public field %s from %s to %s", name, expected.Type(), target.Type())
			}
			expected = expected.Convert(target.Type())
		}
		if !reflect.DeepEqual(expected.Interface(), target.Interface()) {
			t.Errorf("field %s was not copied: got %#v, want %#v", name, target.Interface(), expected.Interface())
		}
	}
}

func TestOptionsConversionAdaptsCallbacks(t *testing.T) {
	var (
		callbackResult    Result
		callbackDiscovery Discovery
		errorURL          string
	)
	options := &Options{
		OnResult:         func(result Result) { callbackResult = result },
		OnDiscoveryEvent: func(discovery Discovery) { callbackDiscovery = discovery },
		OnError:          func(url string, _ error) { errorURL = url },
	}
	converted := toEngineOptions(options)

	input := engine.Result{
		URL:            "https://example.test/items",
		Method:         http.MethodPost,
		Source:         "js",
		Params:         []string{"id"},
		JSONBodyParams: []string{"id"},
		Headers:        map[string]string{"X-Mode": "test"},
		ParamValues:    []base.ParamValue{{Name: "token", Values: []string{"one"}}},
	}
	converted.OnResult(input)
	converted.OnDiscovery(input)
	converted.OnError("https://example.test/fail", nil)

	if callbackResult.URL != input.URL || callbackResult.Source != input.Source {
		t.Fatalf("OnResult received an incomplete result: %#v", callbackResult)
	}
	if errorURL != "https://example.test/fail" {
		t.Fatalf("OnError received URL %q", errorURL)
	}
	if callbackDiscovery.URL != input.URL || callbackDiscovery.Method != input.Method || callbackDiscovery.Params[0] != "id" || callbackDiscovery.Headers["X-Mode"] != "test" {
		t.Fatalf("OnDiscoveryEvent received an incomplete discovery: %#v", callbackDiscovery)
	}
	input.Params[0] = "mutated"
	input.ParamValues[0].Values[0] = "mutated"
	if callbackResult.Params[0] != "id" || callbackResult.ParamValues[0].Values[0] != "one" {
		t.Fatal("callback result shares mutable slices with the engine result")
	}
	if callbackDiscovery.Params[0] != "id" || callbackDiscovery.ParamValues[0].Values[0] != "one" {
		t.Fatal("discovery callback shares mutable slices with the engine result")
	}
}

func TestResultConversionCopiesEveryField(t *testing.T) {
	input := engine.Result{
		URL:         "https://example.test/api",
		Headers:     map[string]string{"Rsc": "1"},
		Method:      http.MethodPost,
		Source:      "form",
		Attribute:   "action",
		Tag:         "form",
		Depth:       2,
		StatusCode:  201,
		ContentType: "application/json",
		Referer:     "https://example.test/",
		Confidence:  "interface",
		Kind:        "curl",
		Params:      []string{"id"},
		ParamValues: []base.ParamValue{{Name: "csrf", Values: []string{"value"}, Kind: "hidden"}},
		Raw:         "curl https://example.test/api",
	}
	got := resultFromEngine(input)
	want := Result{
		URL:         input.URL,
		Headers:     map[string]string{"Rsc": "1"},
		Method:      input.Method,
		Source:      input.Source,
		Attribute:   input.Attribute,
		Tag:         input.Tag,
		Depth:       input.Depth,
		StatusCode:  input.StatusCode,
		ContentType: input.ContentType,
		Referer:     input.Referer,
		Confidence:  input.Confidence,
		Kind:        input.Kind,
		Params:      []string{"id"},
		ParamValues: []base.ParamValue{{Name: "csrf", Values: []string{"value"}, Kind: "hidden"}},
		Raw:         input.Raw,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("result conversion = %#v, want %#v", got, want)
	}

	got.Params[0] = "changed"
	got.Headers["Rsc"] = "changed"
	if input.Headers["Rsc"] != "1" {
		t.Fatal("public result shares request headers")
	}
	got.ParamValues[0].Values[0] = "changed"
	if input.Params[0] != "id" || input.ParamValues[0].Values[0] != "value" {
		t.Fatal("public result shares mutable slices with the engine result")
	}
}

func optionSentinels() *Options {
	options := &Options{}
	value := reflect.ValueOf(options).Elem()
	regex := regexp.MustCompile("sentinel")
	for i := 0; i < value.NumField(); i++ {
		field := value.Field(i)
		switch field.Kind() {
		case reflect.Bool:
			field.SetBool(true)
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			field.SetInt(23)
		case reflect.String:
			field.SetString("sentinel")
		case reflect.Pointer:
			if field.Type() == reflect.TypeOf((*MediaEnvironment)(nil)) {
				environment := DefaultMediaEnvironment()
				field.Set(reflect.ValueOf(&environment))
			} else {
				field.Set(reflect.ValueOf(regex))
			}
		case reflect.Slice:
			item := reflect.MakeSlice(field.Type(), 1, 1)
			switch item.Index(0).Kind() {
			case reflect.String:
				item.Index(0).SetString("sentinel")
			case reflect.Pointer:
				item.Index(0).Set(reflect.ValueOf(regex))
			default:
				panic("unsupported Options slice element type: " + item.Type().Elem().String())
			}
			field.Set(item)
		case reflect.Map:
			field.Set(reflect.ValueOf(http.Header{"X-Sentinel": {"value"}}))
		case reflect.Func:
			if field.Type() == reflect.TypeOf((func(Result))(nil)) {
				field.Set(reflect.ValueOf(func(Result) {}))
			} else if field.Type() == reflect.TypeOf((func(Discovery))(nil)) {
				field.Set(reflect.ValueOf(func(Discovery) {}))
			} else {
				field.Set(reflect.ValueOf(func(string, error) {}))
			}
		default:
			panic("unsupported Options field type: " + field.Type().String())
		}
	}
	return options
}

func TestPublicCrawlerUsesConfiguredUserAgent(t *testing.T) {
	userAgents := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userAgents <- r.UserAgent()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	const wantUA = "basecrawler-public-test/1.0"
	opts := DefaultOptions()
	opts.UserAgent = wantUA
	opts.FollowRobots = false
	opts.FollowSitemap = false
	opts.FuzzPaths = false
	opts.ProbeOpenAPI = false
	opts.RouteExpand = false
	crawler, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer crawler.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := crawler.Crawl(ctx, server.URL+"/"); err != nil {
		t.Fatal(err)
	}
	select {
	case gotUA := <-userAgents:
		if gotUA != wantUA {
			t.Fatalf("request User-Agent = %q, want %q", gotUA, wantUA)
		}
	case <-ctx.Done():
		t.Fatalf("server did not receive a request with User-Agent %q", wantUA)
	}
}
