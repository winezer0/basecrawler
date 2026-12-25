package routeexec

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestDocumentCookieKnownAndIsolated(t *testing.T) {
	opts := ExecOptions{DocumentURL: "https://example.test/app/page", DocumentHTML: []byte(`<main></main>`), DocumentCookies: &DocumentCookieContext{Known: true, Cookies: []*http.Cookie{
		{Name: "visible", Value: "yes", Path: "/app"}, {Name: "hidden", Value: "secret", Path: "/", HttpOnly: true},
		{Name: "other", Value: "no", Path: "/else"}, {Name: "expired", Value: "no", Expires: time.Unix(1, 0)},
	}}}
	source := []byte(`export const routes=[];
if(document.cookie!=="visible=yes")throw Error("visibility:"+document.cookie);
document.cookie="local=one; Path=/app; Secure";
if(!document.cookie.includes("local=one"))throw Error("write");
document.cookie="foreign=no; Domain=foreign.test; Path=/";
if(document.cookie.includes("foreign="))throw Error("domain");
document.cookie="local=; Max-Age=0; Path=/app";
if(document.cookie.includes("local="))throw Error("delete");
document.cookie="local=two; Path=/app";
fetch("/observed",{headers:{Cookie:document.cookie,"X-Trace":"kept"}});`)
	for i := 0; i < 2; i++ {
		got, err := ExtractByExec(source, opts)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Requests) != 1 {
			t.Fatalf("requests=%+v", got.Requests)
		}
		for k := range got.Requests[0].Headers {
			if strings.EqualFold(k, "Cookie") {
				t.Fatal("simulated cookie escaped into request")
			}
		}
		if got.Requests[0].Headers["X-Trace"] != "kept" {
			t.Fatal("unrelated header lost")
		}
	}
}

func TestDocumentCookieUnknownDoesNotPromoteFallback(t *testing.T) {
	for _, html := range [][]byte{nil, []byte(`<main></main>`)} {
		got, err := ExtractByExec([]byte(`export const routes=[];fetch("/before");try{document.cookie.split(";")}catch(e){fetch("/must-not-promote")}fetch("/also-unverified");`), ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: html})
		if !errors.Is(err, ErrCookieContext) {
			t.Fatalf("unknown context not retained: %v", err)
		}
		if len(got.Requests) != 1 || !strings.HasSuffix(got.Requests[0].Raw, "/before") {
			t.Fatalf("unknown branch promoted: %+v", got.Requests)
		}
	}
}

func TestDocumentCookieEmptySecureAndPath(t *testing.T) {
	for _, tc := range []struct{ name, url, source string }{
		{"empty", "https://example.test/app/page", `if(document.cookie!=="")throw Error("not empty");`},
		{"secure", "http://example.test/app/page", `document.cookie="s=1; Secure";if(document.cookie!=="")throw Error("insecure");`},
		{"path", "https://example.test/app/page", `document.cookie="s=1; Path=/app";history.replaceState(null,"","/else/page");if(document.cookie!=="")throw Error("path leak");`},
		{"prefix", "https://example.test/app/page", `document.cookie="__Host-bad=1; Secure; Domain=example.test; Path=/";if(document.cookie!=="")throw Error("bad prefix");`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ExtractByExec([]byte(`export const routes=[];`+tc.source), ExecOptions{DocumentURL: tc.url, DocumentHTML: []byte(`<main></main>`), DocumentCookies: &DocumentCookieContext{Known: true}})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDocumentCookieBoundsAndProtectedWrites(t *testing.T) {
	for _, source := range []string{`document.cookie="big="+"x".repeat(4097);`, `for(let i=0;i<129;i++)document.cookie="k"+i+"=v";`, `document.cookie="hidden=overwrite; Path=/";`} {
		got, err := ExtractByExec([]byte(`export const routes=[];`+source+`fetch("/must-not-run");`), ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<main></main>`), DocumentCookies: &DocumentCookieContext{Known: true, Cookies: []*http.Cookie{{Name: "hidden", Value: "secret", HttpOnly: true}}}})
		if !errors.Is(err, ErrCookieContext) || len(got.Requests) != 0 {
			t.Fatalf("cookie boundary lost: %+v %v", got.Requests, err)
		}
	}
}

func TestDocumentCookieExpiryUsesObservedAndVirtualTime(t *testing.T) {
	origin := time.Now().Add(-time.Minute)
	opts := ExecOptions{TimeOrigin: origin, DocumentURL: "https://example.test/", DocumentHTML: []byte(`<main></main>`), DocumentCookies: &DocumentCookieContext{Known: true, ObservedAt: origin.Add(-2 * time.Second), Cookies: []*http.Cookie{{Name: "old", Value: "gone", MaxAge: 1}}}}
	got, err := ExtractByExec([]byte(`export const routes=[];if(document.cookie!=="")throw Error("expiry extended");document.cookie="short=1; Max-Age=1";setTimeout(()=>{if(document.cookie!=="")throw Error("virtual expiry");fetch("/expired");},1500);`), opts)
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("expiry mismatch: %+v %v", got.Requests, err)
	}
}

func TestDocumentCookieHttpOnlyOverwritesVisibleSnapshot(t *testing.T) {
	_, err := ExtractByExec([]byte(`export const routes=[];if(document.cookie!=="")throw Error("old visible cookie leaked");`), ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<main></main>`), DocumentCookies: &DocumentCookieContext{Known: true, Cookies: []*http.Cookie{{Name: "same", Value: "visible", Path: "/"}, {Name: "same", Value: "hidden", Path: "/", HttpOnly: true}}}})
	if err != nil {
		t.Fatal(err)
	}
}
