package parse

import "testing"

func TestHistoryLiteralRoutes(t *testing.T) {
	cases := []struct{ name, src, path, source string }{
		{"short", `history.pushState({}, '', '/view')`, "/view", "history.pushState"},
		{"esm", `export function go(){window.history.replaceState({a:[1,2], b:f(1,2)}, '', '../view?q=1#tab')}`, "../view?q=1#tab", "history.replaceState"},
		{"comments", `globalThis.history /*x*/ .pushState({name:'a,b'}, '', '#/view')`, "#/view", "history.pushState"},
		{"absolute", `history.pushState(null, '', 'https://example.test/view')`, "https://example.test/view", "history.pushState"},
		{"computed", `history.pushState({}, '', '/view' + id)`, "", ""},
		{"variable", `history.pushState({}, '', path)`, "", ""},
		{"comment only", `// history.pushState({}, '', '/fake')`, "", ""},
		{"string only", `const s="history.pushState({}, '', '/fake')"`, "", ""},
		{"regex only", `const s=/history.pushState({}, '', '\/fake')/`, "", ""},
		{"other receiver", `custom.history.pushState({}, '', '/fake')`, "", ""},
		{"nested receiver", `custom.window.history.pushState({}, '', '/fake')`, "", ""},
		{"wrong argument", `history.pushState('/not-the-url', '')`, "", ""},
		{"unsafe scheme", `history.pushState({}, '', 'javascript:alert(1)')`, "", ""},
		{"escaped", `history.pushState({}, '', '\x2fview')`, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte(tc.src)
			if !LooksLikeBundle(src) {
				t.Fatal("history source was skipped by bundle detection")
			}
			result := ParseBundle(src, Options{ChunkRecover: true})
			var history []Route
			for _, route := range result.Routes {
				if route.Source == "history.pushState" || route.Source == "history.replaceState" {
					history = append(history, route)
				}
			}
			if tc.path == "" {
				if len(history) != 0 {
					t.Fatalf("unexpected history candidates: %+v", history)
				}
			} else if len(history) != 1 || history[0].Path != tc.path || history[0].Source != tc.source {
				t.Fatalf("got %+v, want %s (%s)", history, tc.path, tc.source)
			}
		})
	}
}
