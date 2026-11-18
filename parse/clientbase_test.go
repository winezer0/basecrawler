package parse

import (
	"encoding/json"
	"testing"
)

func TestSourceMapAPIEnvironmentRequiresCode(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   bool
	}{
		{`const api=axios.create({baseURL:import.meta.env.VITE_API_BASE_URL});`, true},
		{`// VITE_API_BASE_URL documentation only`, false},
		{`const example="VITE_API_BASE_URL";`, false},
	} {
		body, _ := json.Marshal(map[string]any{"version": 3, "sourcesContent": []string{tc.source}})
		if got := SourceMapUsesAPIEnvironment(body); got != tc.want {
			t.Errorf("%s: %v", tc.source, got)
		}
	}
}

func TestCompiledAPIBase(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{`const api=axios.create({baseURL: true ? "https://api.example.test/v2" : 0});`, "https://api.example.test/v2"},
		{`const api=axios.create({baseURL:"https://a.test"+"/v2"});`, "https://a.test/v2"},
		{`const api=axios.create({baseURL:"https://a.test"+dynamic});`, ""},
		{`const api=axios.create({baseURL:"https://a.test"&&dynamic});`, ""},
		{`const a=axios.create({baseURL:"https://a.test"||0}); const b=axios.create({baseURL:"https://a.test"});`, "https://a.test"},
		{`const a={baseURL:"https://a.test"}; const b={baseURL:"https://b.test"};`, ""},
		{`const a={baseURL:"https://a.test"};`, ""},
		{`const a=axios.create({baseURL:"https://a.test"}); const b=axios.create({baseURL:"https://b.test"});`, ""},
		{`const a=axios.create({baseURL:"https://a.test"}); const b=axios.create({baseURL:env.API});`, ""},
		{`const a=axios.create({baseURL:"https://a.test"}); const b=axios.create({baseURL:"/local"});`, ""},
		{"const example = `baseURL: \"https://example.test\"`;", ""},
		{`const api={baseURL: import.meta.env.VITE_API_BASE_URL};`, ""},
	} {
		if got := CompiledAPIBase(tc.src); got != tc.want {
			t.Errorf("%s: got %s want %s", tc.src, got, tc.want)
		}
	}
}
