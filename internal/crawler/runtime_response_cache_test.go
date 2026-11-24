package crawler

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/winezer0/basecrawler/fetcher"
	"github.com/winezer0/basecrawler/internal/routeexec"
)

func TestPublicRuntimeResponseReuseRequiresFreshExplicitPermission(t *testing.T) {
	for _, tc := range []struct {
		name, control, vary, cookie, age, date string
		auth, allowed                          bool
	}{
		{name: "public", control: "public, max-age=60", allowed: true},
		{name: "implicit", control: "max-age=60"},
		{name: "private", control: "private, max-age=60"},
		{name: "no-store", control: "public, max-age=60, no-store"},
		{name: "vary-cookie", control: "public, max-age=60", vary: "Cookie"},
		{name: "set-cookie", control: "public, max-age=60", cookie: "sid=private"},
		{name: "authored-headers", control: "public, max-age=60", auth: true},
		{name: "expired-age", control: "public, max-age=60", age: "61"},
		{name: "shared-cache-disabled", control: "public, max-age=60, s-maxage=0"},
		{name: "conflicting-max-age", control: "public, max-age=60, max-age=120"},
		{name: "expired-date", control: "public, max-age=60", date: time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := New(testNoProbeOptions())
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			first, _ := url.Parse("https://example.test/first")
			second, _ := url.Parse("https://example.test/second")
			endpoint, _ := url.Parse("https://example.test/input")
			headers := map[string]string{}
			if tc.auth {
				headers["Authorization"] = "Bearer private"
			}
			header := http.Header{}
			header.Set("Cache-Control", tc.control)
			header.Set("Vary", tc.vary)
			header.Set("Set-Cookie", tc.cookie)
			header.Set("Age", tc.age)
			header.Set("Date", tc.date)
			c.rememberRuntimeResponse(&fetcher.Response{URL: endpoint, StatusCode: 200, Header: header, Body: []byte("observed")}, task{url: endpoint, documentURL: first, headers: headers})
			c.moduleTasks = map[string]task{"second": {documentURL: second}}
			key := routeexec.ResponseKey("GET", endpoint.String(), headers)
			_, found := c.moduleExecOptions("second").HTTPResponses[key]
			if found != tc.allowed {
				t.Fatalf("reuse=%v want=%v", found, tc.allowed)
			}
			_, ready := c.runtimeResponseInputRevision(second.String() + "\n" + key)
			if ready != tc.allowed {
				t.Fatalf("replay readiness=%v want=%v", ready, tc.allowed)
			}
		})
	}
}
