package parse

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSourceMapMultipleClientBindings(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"version": 3, "sources": []string{"src/clients.ts", "src/api.ts"}, "sourcesContent": []string{
		`export const a=axios.create({baseURL:"https://a.example.test/v1"});export const b=axios.create({baseURL:"https://b.example.test"});`,
		`import {a as first,b as second} from './clients';first.get('/api/same');second.get('/api/same');second.post('/api/items',{name:'x'});`,
	}})
	got := map[string]bool{}
	for _, r := range FromSourceMap(body) {
		if r.Tag == "src/api.ts" {
			got[r.Method+" "+r.Raw] = true
			if strings.HasPrefix(r.Raw, "/api/") {
				t.Errorf("retained wrong frontend endpoint: %+v", r)
			}
		}
	}
	for _, want := range []string{"GET https://a.example.test/v1/api/same", "GET https://b.example.test/api/same", "POST https://b.example.test/api/items"} {
		if !got[want] {
			t.Errorf("missing %s: %v", want, got)
		}
	}
}

func TestSourceMapClientAmbiguity(t *testing.T) {
	for _, src := range []string{
		`const a=axios.create({baseURL:'https://a.test'});a=other;a.get('/api/item');`,
		`const a=axios.create({baseURL:'https://a.test'});function f(a){a.get('/api/item');}`,
		`const a=axios.create({baseURL:process.env.API_URL});const b=axios.create({baseURL:process.env.OTHER_API_URL});a.get('/api/item');`,
	} {
		body, _ := json.Marshal(map[string]any{"version": 3, "sources": []string{"api.ts"}, "sourcesContent": []string{src}})
		for _, r := range FromSourceMap(body) {
			if strings.Contains(r.Raw, "/api/item") && r.Confidence != "clue" {
				t.Errorf("ambiguous binding became sendable: %+v", r)
			}
		}
	}
}

func TestSourceMapEnvironmentNames(t *testing.T) {
	for _, env := range []string{"import.meta.env.VITE_API_BASE_URL", "process.env.REACT_APP_API_URL", "process.env.NEXT_PUBLIC_API_BASE_URL", "process.env.VUE_APP_BASE_API"} {
		body, _ := json.Marshal(map[string]any{"sourcesContent": []string{"const a=axios.create({baseURL:" + env + "});"}})
		if !SourceMapUsesAPIEnvironment(body) {
			t.Errorf("unrecognized environment %s", env)
		}
	}
}
