package routeexec

import (
	"strings"
	"testing"
)

func TestNativeFormSuccessfulControlsAndSubmitter(t *testing.T) {
	for _, tc := range []struct{ name, html, method, target, body string }{
		{"get", `<form action="/submit?old=1"><input name="q" value="a+b &amp; c"><input name="tag" value="x"><input name="tag" value="y"><input disabled name="disabled" value="bad"><input type="checkbox" name="unchecked" value="bad"><button>Go</button></form>`, "GET", "https://example.test/submit?q=a%2Bb+%26+c&tag=x&tag=y", ""},
		{"post", `<form action="/submit" method="post"><input name="q" value="blue"><button name="send" value="yes">Go</button></form>`, "POST", "https://example.test/submit", "q=blue&send=yes"},
		{"current", `<base href="/wrong/"><form action=""><input name="q" value="current"><button>Go</button></form>`, "GET", "https://example.test/page?q=current", ""},
		{"override", `<form action="/wrong" method="get"><input name="q" value="blue"><button formaction="/right" formmethod="post">Go</button></form>`, "POST", "https://example.test/right", "q=blue"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExtractByExec([]byte(`export const routes=[];`), ExecOptions{DocumentURL: "https://example.test/page?old=1", DocumentHTML: []byte(tc.html), ExploreInteractions: true})
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Requests) != 1 {
				t.Fatalf("requests=%+v", got.Requests)
			}
			r := got.Requests[0]
			if r.Raw != tc.target || r.Method != tc.method {
				t.Fatalf("request=%+v", r)
			}
			if tc.method == "POST" && (r.RequestBody == nil || *r.RequestBody != tc.body) {
				t.Fatalf("body=%v", r.RequestBody)
			}
		})
	}
}

func TestNativeFormUnsupportedOrInvalidControlsAreNotInvented(t *testing.T) {
	for _, html := range []string{
		`<form action="/must-not-send"><input required name="q"><button>Go</button></form>`,
		`<form action="/must-not-send" method="post" enctype="multipart/form-data"><input name="q" value="blue"><button>Go</button></form>`,
		`<form action="/must-not-send"><input type="file" name="q"><button>Go</button></form>`,
	} {
		got, err := ExtractByExec([]byte(`export const routes=[];`), ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(html), ExploreInteractions: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range got.Requests {
			if strings.Contains(r.Raw, "must-not-send") {
				t.Fatalf("unsupported submission=%+v", r)
			}
		}
	}
}
