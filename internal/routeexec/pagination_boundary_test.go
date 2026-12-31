package routeexec

import (
	"errors"
	"strings"
	"testing"
)

// A known initial request does not prove the layout-dependent next request.
func TestPaginationRequiresObservedStylesAndScrollExtent(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		styles       map[string][]byte
		want         error
	}{
		{
			name:   "excluded-style-before-request",
			source: `export const routes=[];getComputedStyle(document.getElementById('loading')).display;fetch('/not-issued');`,
			want:   ErrStylesheetExcluded,
		},
		{
			name:   "observed-style-does-not-prove-scroll-extent",
			source: `export const routes=[];fetch('/initial');let cursor=4;window.addEventListener('scroll',()=>{const remaining=document.documentElement.scrollHeight-innerHeight;if(Math.abs(scrollY-remaining)<=1){cursor++;fetch('/next?cursor='+cursor);}});window.scrollTo(0,10);`,
			styles: map[string][]byte{"https://example.test/theme.css": []byte(`body{margin:0}`)},
			want:   ErrExecutionPending,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var dependencies []string
			got, err := ExtractByExec([]byte(tc.source), ExecOptions{
				SourceURL: "https://example.test/app.js", DocumentURL: "https://example.test/",
				DocumentHTML: []byte(`<link rel="stylesheet" href="/theme.css"><div id="loading">Loading</div>`),
				Stylesheets:  tc.styles, ExploreInteractions: true,
				StylesheetExcluded: func(u string) bool { return strings.HasSuffix(u, ".css") },
				OnDependency:       func(u string) { dependencies = append(dependencies, u) },
			})
			if !errors.Is(err, tc.want) || len(dependencies) != 0 {
				t.Fatalf("err=%v dependencies=%v requests=%+v", err, dependencies, got.Requests)
			}
			want := 0
			if tc.styles != nil {
				want = 1
			}
			if len(got.Requests) != want || want == 1 && got.Requests[0].Raw != "https://example.test/initial" {
				t.Fatalf("invented pagination request: %+v", got.Requests)
			}
		})
	}
}
