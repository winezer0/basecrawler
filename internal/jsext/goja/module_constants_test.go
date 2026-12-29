package goja

import "testing"

func TestModuleConstants(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      string
	}{
		{"named", `export const tag="shared"`, "shared"},
		{"alias", `const value="shared";export {value as tag}`, "shared"},
		{"mutable", `export let tag="shared"`, ""},
		{"call", `export const tag=unknown()`, ""},
		{"getter", `export const tag={get value(){return "shared"}}`, ""},
		{"fake helper", `const fake={};const value='unsafe';function __export(){};__export(fake,{tag:()=>value});export const other='ok'`, ""},
		{"oversized", `export const tag='` + string(make([]byte, 4097)) + `'`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ModuleConstants([]byte(tc.src), nil)
			if got["tag"] != tc.want {
				t.Fatalf("got %+v", got)
			}
		})
	}
	imports := map[string]map[string]string{"./shared.js": {"tag": "shared"}}
	for _, src := range []string{`import {tag as value} from './shared.js';fetch('/api?source='+value)`, `import {tag} from './shared.js';export async function load(){await fetch('/api?source='+tag)}`} {
		rows, err := ExtractWithImports([]byte(src), imports)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, row := range rows {
			found = found || row.URL == "/api?source=shared" && row.Confidence == "certain"
		}
		if !found {
			t.Fatalf("missing: %+v", rows)
		}
	}
	for _, src := range []string{`import {tag} from './shared.js';function f(tag){fetch('/api?source='+tag)}`, `import * as ns from './shared.js';function f(ns){fetch('/api?source='+ns.tag)}`} {
		rows, err := ExtractWithImports([]byte(src), imports)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.URL == "/api?source=shared" && row.Confidence == "certain" {
				t.Fatalf("shadow propagated: %+v", row)
			}
		}
	}
}

func TestDefaultExportIsNotConfusedWithMutableNamedBinding(t *testing.T) {
	for _, source := range []string{`export default 'shared'`, `export let tag='unsafe';export {tag as default}`} {
		if values := ModuleConstants([]byte(source), nil); len(values) != 0 {
			t.Fatalf("unsupported default export guessed: %+v", values)
		}
	}
}
