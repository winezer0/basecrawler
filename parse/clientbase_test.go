package parse

import "testing"

func TestCompiledAPIBase(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{`const api=axios.create({baseURL: true ? "https://api.example.test/v2" : 0});`, "https://api.example.test/v2"},
		{`const a=axios.create({baseURL:"https://a.test"||0}); const b=axios.create({baseURL:"https://a.test"});`, "https://a.test"},
		{`const a={baseURL:"https://a.test"}; const b={baseURL:"https://b.test"};`, ""},
		{`const a={baseURL:"https://a.test"};`, ""},
		{`const a=axios.create({baseURL:"https://a.test"}); const b=axios.create({baseURL:"https://b.test"});`, ""},
		{`const a=axios.create({baseURL:"https://a.test"}); const b=axios.create({baseURL:env.API});`, ""},
		{"const example = `baseURL: \"https://example.test\"`;", ""},
		{`const api={baseURL: import.meta.env.VITE_API_BASE_URL};`, ""},
	} {
		if got := CompiledAPIBase(tc.src); got != tc.want {
			t.Errorf("%s: got %s want %s", tc.src, got, tc.want)
		}
	}
}
