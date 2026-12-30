package parse

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func webpackDeferredFixture(t *testing.T) (string, string) {
	t.Helper()
	runtime, err := os.ReadFile("testdata/webpack_deferred_runtime.js")
	if err != nil {
		t.Fatal(err)
	}
	entry, err := os.ReadFile("testdata/webpack_deferred_entry.js")
	if err != nil {
		t.Fatal(err)
	}
	return string(runtime), string(entry)
}

func TestWebpackDeferredCompiled(t *testing.T) {
	runtime, entry := webpackDeferredFixture(t)
	got := ParseWebpackDeferred([][]byte{[]byte(runtime), []byte(entry)})
	want := []BundleResult{{Chunks: []Chunk{
		{ID: "catalog", Path: "/fixture/split/chunks/catalog.js", Source: "webpack.deferred-id"},
		{ID: "profile", Path: "/fixture/split/chunks/profile.js", Source: "webpack.deferred-id"},
	}}, {}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v / %#v want %#v", got[0], got[1], want)
	}
}

func TestWebpackDeferredRejectsUnprovenAssociation(t *testing.T) {
	runtime, entry := webpackDeferredFixture(t)
	for _, tc := range []struct {
		name    string
		scripts []string
	}{
		{"reversed", []string{entry, runtime}},
		{"foreign-global", []string{runtime, strings.ReplaceAll(entry, "webpackChunkfixture_split", "otherRegistry")}},
		{"duplicate-runtime", []string{runtime, runtime, entry}},
		{"unknown-intervening", []string{runtime, `doUnknownWork();`, entry}},
		{"eval-carrier", []string{runtime, `eval("" );` + entry}},
		{"factory-rewrite", []string{runtime, strings.ReplaceAll(entry, `document.getElementById("load")`, `__webpack_require__.e=x=>{};document.getElementById("load")`)}},
		{"factory-alias", []string{runtime, strings.ReplaceAll(entry, `document.getElementById("load")`, `var alias=__webpack_require__;document.getElementById("load")`)}},
		{"factory-escape", []string{runtime, strings.ReplaceAll(entry, `document.getElementById("load")`, `unknown(__webpack_require__);document.getElementById("load")`)}},
		{"disconnected-table", []string{strings.ReplaceAll(runtime, `__webpack_require__.m[moduleId] = moreModules[moduleId]`, `other[moduleId] = moreModules[moduleId]`), entry}},
		{"disconnected-require", []string{strings.ReplaceAll(runtime, `__webpack_modules__[moduleId](module, module.exports, __webpack_require__)`, `__webpack_modules__[moduleId](module, module.exports, unknown)`), entry}},
		{"disconnected-entry", []string{strings.ReplaceAll(runtime, `runtime(__webpack_require__)`, `runtime(unknown)`), entry}},
		{"registry-replacement", []string{runtime, `self["webpackChunkfixture_split"]=[];` + entry}},
		{"unproven-registry-consumer", []string{runtime + strings.ReplaceAll(runtime, `__webpack_require__.p = "/fixture/split/"`, `__webpack_require__.p = unknownPath`), entry}},
		{"module-table-reassigned", []string{strings.ReplaceAll(runtime, `// expose the modules object`, `__webpack_modules__ = unknownTable; // expose the modules object`), entry}},
		{"callback-data-reassigned", []string{strings.ReplaceAll(runtime, `var [chunkIds, moreModules, runtime] = data;`, `data = unknownData; var [chunkIds, moreModules, runtime] = data;`), entry}},
		{"registry-escape", []string{strings.ReplaceAll(runtime, `chunkLoadingGlobal.forEach`, `unknown(chunkLoadingGlobal);chunkLoadingGlobal.forEach`), entry}},
		{"truncated-syntax", []string{runtime, entry[:len(entry)-10]}},
		{"unknown-id", []string{runtime, strings.NewReplacer(`"catalog"`, `unknownId`, `"profile"`, `otherId`).Replace(entry)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var input [][]byte
			for _, s := range tc.scripts {
				input = append(input, []byte(s))
			}
			got := ParseWebpackDeferred(input)
			for _, r := range got {
				if len(r.Chunks) > 0 {
					t.Fatalf("unproven association emitted %+v", r)
				}
			}
		})
	}
}

func TestWebpackDeferredBudgets(t *testing.T) {
	runtime, entry := webpackDeferredFixture(t)
	for _, scripts := range [][][]byte{
		{[]byte(runtime + strings.Repeat(" ", 2<<20)), []byte(entry)},
		make([][]byte, 33),
		{make([]byte, 2<<20), make([]byte, 2<<20), make([]byte, 2<<20), make([]byte, 2<<20), []byte(entry)},
	} {
		got := ParseWebpackDeferred(scripts)
		limited := false
		for _, r := range got {
			limited = limited || r.Truncated
			if len(r.Chunks) > 0 {
				t.Fatal("budget exceeded with results")
			}
		}
		if !limited {
			t.Fatal("missing explicit parser limit")
		}
	}
}

func TestWebpackDeferredNamesAndIDs(t *testing.T) {
	runtime, entry := webpackDeferredFixture(t)
	// Receiver spelling, registration global spelling and explicit IDs are
	// arbitrary compiler choices, not site or webpack variable names.
	replace := strings.NewReplacer("__webpack_require__", "loader", "webpackChunkfixture_split", "customProjectChunks", `"catalog"`, `7`, `"profile"`, `"account"`)
	got := ParseWebpackDeferred([][]byte{[]byte(replace.Replace(runtime)), []byte(replace.Replace(entry))})
	if len(got[0].Chunks) != 2 || got[0].Chunks[0].ID != "7" || got[0].Chunks[1].ID != "account" {
		t.Fatalf("renamed runtime failed: %+v", got)
	}
}

func BenchmarkWebpackDeferredCompiled(b *testing.B) {
	runtime, err := os.ReadFile("testdata/webpack_deferred_runtime.js")
	if err != nil {
		b.Fatal(err)
	}
	entry, err := os.ReadFile("testdata/webpack_deferred_entry.js")
	if err != nil {
		b.Fatal(err)
	}
	scripts := [][]byte{runtime, entry}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if len(ParseWebpackDeferred(scripts)[0].Chunks) != 2 {
			b.Fatal("chunks missing")
		}
	}
}
