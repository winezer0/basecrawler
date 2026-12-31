package routeexec

import "testing"

func TestRootModuleStaticCycleUsesPartialExports(t *testing.T) {
	source := []byte(`import {check} from './child.js';export const token='root';if(check()!==token)throw Error('root identity lost');fetch('/cycle-ok');`)
	got, err := ExtractByExec(source, ExecOptions{SourceURL: "https://example.test/entry.js", Modules: map[string][]byte{
		"https://example.test/child.js": []byte(`import * as root from './entry.js';export function check(){return root.token;}`),
	}})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/cycle-ok" {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestRootModuleDynamicCycleDoesNotRepeatSideEffects(t *testing.T) {
	source := []byte(`globalThis.starts=(globalThis.starts||0)+1;export let token='root';import('./child.js').then(m=>{token='updated';if(starts!==1||m.check()!==token)throw Error('duplicate root or stale binding');fetch('/singleton-ok');});`)
	got, err := ExtractByExec(source, ExecOptions{SourceURL: "https://example.test/entry.js", Modules: map[string][]byte{
		"https://example.test/entry.js": source,
		"https://example.test/child.js": []byte(`import * as root from './entry.js';export function check(){return root.token;}`),
	}})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/singleton-ok" {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestRootModuleCacheKeepsQueryIdentitiesDistinct(t *testing.T) {
	source := []byte(`export const token='root';import('./entry.js?variant=other').then(m=>{if(m.token!=='other')throw Error('query collapsed');fetch('/different-query');});`)
	got, err := ExtractByExec(source, ExecOptions{SourceURL: "https://example.test/entry.js", Modules: map[string][]byte{
		"https://example.test/entry.js?variant=other": []byte(`export const token='other';`),
	}})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/different-query" {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}
