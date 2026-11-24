package routeexec

import (
	"strings"
	"testing"
)

func TestObservedImportMapResolution(t *testing.T) {
	opts := ExecOptions{DocumentURL: "https://example.test/app/", DocumentHTML: []byte(`<script type="importmap">{"imports":{"#entry":"./entry.js","pkg/":"./lib/","blocked":null,"bad/":"./file.js"},"scopes":{"./nested/":{"#entry":"./scoped.js"},"./nested/deep/":{"extra":"./extra.js"}}}</script><template><script type="importmap">{"imports":{"inert":"./wrong.js"}}</script></template>`)}
	mapping := observedImportMap(opts)
	for _, test := range []struct {
		parent, id, want string
		ok               bool
	}{
		{"https://example.test/app/main.js", "#entry", "https://example.test/app/entry.js", true},
		{"https://example.test/app/nested/main.js", "#entry", "https://example.test/app/scoped.js", true},
		{"https://example.test/app/nested/deep/main.js", "#entry", "https://example.test/app/scoped.js", true},
		{"https://example.test/app/main.js", "pkg/a.js", "https://example.test/app/lib/a.js", true},
		{"https://example.test/app/main.js", "pkg/../escape.js", "", true},
		{"https://example.test/app/main.js", "blocked", "", true},
		{"https://example.test/app/main.js", "bad/a.js", "", true},
		{"https://example.test/app/main.js", "inert", "", false},
	} {
		t.Run(test.parent+test.id, func(t *testing.T) {
			got, ok := mapping.resolve(test.parent, test.id)
			if got != test.want || ok != test.ok {
				t.Fatalf("got=(%q,%v) want=(%q,%v)", got, ok, test.want, test.ok)
			}
		})
	}
}

func TestObservedImportMapLoadsActualNamedModule(t *testing.T) {
	opts := ExecOptions{SourceURL: "https://example.test/entry.js", DocumentURL: "https://example.test/", DocumentHTML: []byte(`<script type="importmap">{"imports":{"#application":"/actual.js"}}</script>`), Modules: map[string][]byte{"https://example.test/actual.js": []byte(`export const endpoint='/actual?from=map';`)}}
	got, err := ExtractByExec([]byte(`import {endpoint} from '#application';fetch(endpoint);`), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/actual?from=map" {
		t.Fatalf("requests=%+v", got.Requests)
	}
}

func TestBlockedImportMapDoesNotFallBackToStub(t *testing.T) {
	_, err := ExtractByExec([]byte(`import 'blocked';fetch('/wrong');`), ExecOptions{SourceURL: "https://example.test/entry.js", DocumentURL: "https://example.test/", DocumentHTML: []byte(`<script type="importmap">{"imports":{"blocked":null}}</script>`)})
	if err == nil || !strings.Contains(err.Error(), "import map blocks module") {
		t.Fatalf("err=%v", err)
	}
}
