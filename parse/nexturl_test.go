package parse

import (
	"encoding/json"
	"strconv"
	"testing"
)

func TestNextURLObjectBinding(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{`{"pathname":"/blog/[slug]","query":{"slug":"hello world","view":"full"}}`, "/blog/hello%20world?view=full"},
		{`{"pathname":"/items/[id]","query":{"id":42,"active":true}}`, "/items/42?active=true"},
		{`{"pathname":"/docs/[...parts]","query":{"parts":["a","b"]}}`, "/docs/a/b"},
		{`{"pathname":"/docs/[[...parts]]","query":{}}`, "/docs"},
		{`{"pathname":"/blog/[slug]","query":{"id":"unrelated"}}`, ""},
		{`{"pathname":"/blog/[slug]","query":{"slug":["a","b"]}}`, ""},
		{`{"pathname":"/blog/[slug]","query":{"slug":"../admin"}}`, ""},
		{`{"pathname":"/blog/[slug]","query":{"slug":".."}}`, ""},
	} {
		var object map[string]any
		if err := json.Unmarshal([]byte(test.input), &object); err != nil {
			t.Fatal(err)
		}
		got, ok := ResolveNextURLObject(object)
		if got != test.want || ok != (test.want != "") {
			t.Errorf("%s: got %q/%v, want %q", test.input, got, ok, test.want)
		}
	}
}

func TestFlightURLObjectsDoNotCrossBind(t *testing.T) {
	body := []byte(`0:[{"href":{"pathname":"/blog/[slug]","query":{"slug":"first"}}},{"href":{"pathname":"/blog/[slug]"},"query":{"slug":"wrong"}}]`)
	got := ParseFlight(body)
	found := false
	for _, r := range got {
		if r.Raw == "/blog/first" && r.Evidence == "bound-route-parameters" {
			found = true
		}
		if r.Raw == "/blog/wrong" {
			t.Fatal("cross-bound unrelated query")
		}
	}
	if !found {
		t.Fatalf("missing bound route: %+v", got)
	}
}

func TestInlineFlightSplitModelsAndTextNoise(t *testing.T) {
	noise := `{"href":"/not-a-model-target"}`
	parts := []string{`0:{"href":"/real`, `-page"}` + "\n", "1:T" + strconv.FormatInt(int64(len(noise)), 16) + "," + noise}
	var script string
	for _, part := range parts {
		encoded, _ := json.Marshal(part)
		script += "self.__next_f.push([1," + string(encoded) + "]);"
	}
	got := FromNextFlight(script)
	if len(got) != 1 || got[0].Raw != "/real-page" {
		t.Fatalf("split model: %+v", got)
	}
}

func TestInlineFlightMixedPushFormsKeepTransportOrder(t *testing.T) {
	first, _ := json.Marshal(`0:{"href":"/correct`)
	second, _ := json.Marshal(`-order"}` + "\n")
	script := "(self.__next_f=self.__next_f||[]).push([1," + string(first) + "]);self.__next_f.push([1," + string(second) + "]);"
	got := FromNextFlight(script)
	if len(got) != 1 || got[0].Raw != "/correct-order" {
		t.Fatalf("transport reordered: %+v", got)
	}
}

func TestInlineFlightTextRecordCannotBecomeURLByFallback(t *testing.T) {
	noise := `{"href":"/fake"}`
	encoded, _ := json.Marshal("0:T" + strconv.FormatInt(int64(len(noise)), 16) + "," + noise)
	got := FromNextFlight("self.__next_f.push([1," + string(encoded) + "])")
	if len(got) != 0 {
		t.Fatalf("text record leaked URLs: %+v", got)
	}
	requests, err := ParseHTML([]byte("<script>self.__next_f.push([1,"+string(encoded)+"])</script>"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range requests {
		if request.Raw == "/fake" {
			t.Fatalf("HTML fallback scanned Flight text as JS: %+v", requests)
		}
	}
}

func TestInlineFlightAbsoluteURL(t *testing.T) {
	encoded, _ := json.Marshal(`0:{"href":"https://other.test/docs"}`)
	got := FromNextFlight("self.__next_f.push([1," + string(encoded) + "])")
	if len(got) != 1 || got[0].Raw != "https://other.test/docs" {
		t.Fatalf("missing absolute URL: %+v", got)
	}
}
