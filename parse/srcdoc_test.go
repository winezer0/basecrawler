package parse

import "testing"

func TestIframeSrcdocOverridesFallback(t *testing.T) {
	for _, body := range []string{`<iframe src="/fallback" srcdoc=""></iframe>`, `<iframe src="/fallback" srcdoc="&lt;a href='/inner'&gt;X&lt;/a&gt;"></iframe>`} {
		requests, err := ParseHTML([]byte(body), DefaultOptions())
		if err != nil {
			t.Fatal(err)
		}
		for _, request := range requests {
			if request.Raw == "/fallback" {
				t.Fatalf("overridden fallback extracted: %+v", request)
			}
		}
	}
	requests, err := ParseHTML([]byte(`<iframe src="/ordinary"></iframe>`), DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 1 || requests[0].Raw != "/ordinary" {
		t.Fatalf("ordinary frame changed: %+v", requests)
	}
}
