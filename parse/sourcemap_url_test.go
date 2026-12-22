package parse

import (
	"net/http"
	"reflect"
	"testing"
)

func TestParseSourceMapURLReferencesForJSAndCSS(t *testing.T) {
	src := []byte(`//# sourceMappingURL=app.js.map
/*# sourceMappingURL=theme.css.map */
//# sourceMappingURL=app.js.map
`)
	got := ParseSourceMapURLReferences(src)
	want := []Request{
		{Raw: "app.js.map", Method: http.MethodGet, Source: "sourcemap"},
		{Raw: "theme.css.map", Method: http.MethodGet, Source: "sourcemap"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseSourceMapURLReferences() = %#v, want %#v", got, want)
	}
}

func TestParseSourceMapURLReferencesRejectsEscapedLineBreakTail(t *testing.T) {
	src := []byte(`//# sourceMappingURL=add-base-path.js.map\n\n\n;\n`)
	if got := ParseSourceMapURLReferences(src); len(got) != 0 {
		t.Fatalf("escaped line-break tail must not become a map URL: %+v", got)
	}
}
