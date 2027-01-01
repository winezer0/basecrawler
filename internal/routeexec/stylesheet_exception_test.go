package routeexec

import (
	"errors"
	"strings"
	"testing"
)

func TestExcludedStylesheetTimerRetainsTypedBoundary(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];fetch('/observed');setTimeout(()=>{getComputedStyle(document.getElementById('loading')).display;fetch('/not-observed');},10);`), ExecOptions{
		SourceURL: "https://example.test/app.js", DocumentURL: "https://example.test/",
		DocumentHTML:       []byte(`<link rel="stylesheet" href="/theme.css"><div id="loading">Loading</div>`),
		StylesheetExcluded: func(u string) bool { return strings.HasSuffix(u, ".css") },
	})
	if !errors.Is(err, ErrStylesheetExcluded) || !strings.Contains(err.Error(), "https://example.test/theme.css") || !strings.Contains(err.Error(), "execute timer task") {
		t.Fatalf("timer lost the stylesheet boundary: %v", err)
	}
	if len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/observed" {
		t.Fatalf("request evidence changed: %+v", got.Requests)
	}
}

func TestExcludedStylesheetDoesNotMaskUnrelatedTypeError(t *testing.T) {
	for _, source := range []string{
		`export const routes=[];setTimeout(()=>{throw new TypeError('stylesheet excluded by policy: fake');},10);`,
		`export const routes=[];setTimeout(()=>{try {getComputedStyle(document.getElementById('loading')).display;}catch(e){if(!(e instanceof TypeError))throw new Error('wrong exception type');}throw new Error('independent failure');},10);`,
	} {
		_, err := ExtractByExec([]byte(source), ExecOptions{SourceURL: "https://example.test/app.js", DocumentURL: "https://example.test/", DocumentHTML: []byte(`<link rel="stylesheet" href="/theme.css"><div id="loading">Loading</div>`), StylesheetExcluded: func(u string) bool { return strings.HasSuffix(u, ".css") }})
		if err == nil || errors.Is(err, ErrStylesheetExcluded) || strings.Contains(err.Error(), "wrong exception type") {
			t.Fatalf("unrelated error was misclassified: %v", err)
		}
	}
}
