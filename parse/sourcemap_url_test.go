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
