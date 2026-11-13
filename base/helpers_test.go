package base

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestPathShaped(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"/api/v1", true},
		{"//cdn.example.test/app.js", true},
		{"./assets/app.js", true},
		{"../api/users", true},
		{"http://example.test/a", true},
		{"https://example.test/a", true},
		{"", false},
		{"assets/app.js", false},
		{"/api v1", false},
		{strings.Repeat("a", 2049), false},
	} {
		if got := PathShaped(tc.value); got != tc.want {
			t.Errorf("PathShaped(%q) = %v, want %v", tc.value, got, tc.want)
		}
	}
}

func TestAttrVal(t *testing.T) {
	node := &html.Node{Attr: []html.Attribute{
		{Key: "HREF", Val: "/page"},
		{Namespace: "xlink", Key: "href", Val: "/icon.svg"},
	}}
	if got, ok := AttrVal(node, "href"); !ok || got != "/page" {
		t.Fatalf("case-insensitive attr = %q, %v", got, ok)
	}
	if got, ok := AttrVal(&html.Node{Attr: node.Attr[1:]}, "href"); !ok || got != "/icon.svg" {
		t.Fatalf("xlink attr = %q, %v", got, ok)
	}
	if _, ok := AttrVal(node, "src"); ok {
		t.Fatal("missing attr should not be found")
	}
}

func TestIsStaticAsset(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"/img/logo.PNG?width=2", true},
		{"/font/site.woff2#v1", true},
		{"/api/users.json", false},
		{"/download", false},
	} {
		if got := IsStaticAsset(tc.value); got != tc.want {
			t.Errorf("IsStaticAsset(%q) = %v, want %v", tc.value, got, tc.want)
		}
	}
}

func TestJSONURL(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"https://example.test/api", true},
		{"/api/users", true},
		{"/", false},
		{"//cdn.example.test", false},
		{"#section", false},
		{"relative/path", false},
		{"/api users", false},
		{strings.Repeat("a", 2049), false},
	} {
		if got := JSONURL(tc.value); got != tc.want {
			t.Errorf("JSONURL(%q) = %v, want %v", tc.value, got, tc.want)
		}
	}
}

func TestUnescapeJSString(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  string
	}{
		{"plain", "plain"},
		{`\/api\x2fv1\n`, "/api/v1\n"},
		{`\u002fapi`, "/api"},
		{`\q`, "q"},
	} {
		got, ok := UnescapeJSString(tc.value)
		if !ok || got != tc.want {
			t.Errorf("UnescapeJSString(%q) = %q, %v; want %q", tc.value, got, ok, tc.want)
		}
	}
	for _, value := range []string{`\`, `\x0`, `\xzz`, `\u12`} {
		if _, ok := UnescapeJSString(value); ok {
			t.Errorf("UnescapeJSString(%q) should reject malformed escape", value)
		}
	}
}
