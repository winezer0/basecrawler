package parse

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSourceMapSearchParamsKeys(t *testing.T) {
	for _, tc := range []struct{ code, want string }{
		{"const q = new URLSearchParams(); q.set('p', String(page)); q.append('keyword', keyword); api.get(`/api/search?${q.toString()}`)", "/api/search?p={p}&keyword={keyword}"},
		{"const q = new URLSearchParams({p: String(p), size: String(size)}); api.get(`/api/search?${q.toString()}`)", "/api/search?p={p}&size={size}"},
		{"function a(){const q = new URLSearchParams(); q.set('other', x)} function b(){const q = new URLSearchParams(); q.set('name', x); api.get(`/api/search?${q.toString()}`)}", "/api/search?name={name}"},
		{"const q = new URLSearchParams(input); api.get(`/api/search?${q.toString()}`)", "/api/search?EXPR"},
		{"const q = new URLSearchParams(); q.set(dynamicKey, x); api.get(`/api/search?${q.toString()}`)", "/api/search?EXPR"},
	} {
		body, _ := json.Marshal(map[string]any{"version": 3, "sources": []string{"api.ts"}, "sourcesContent": []string{tc.code}})
		rows := FromSourceMap(body)
		found := false
		for _, row := range rows {
			if row.Raw == tc.want {
				found = true
			}
			if !strings.Contains(tc.want, "EXPR") && strings.Contains(row.Raw, "/api/search?EXPR") {
				t.Errorf("unresolved duplicate survived: %+v", row)
			}
		}
		if !found {
			t.Errorf("missing %s: %+v", tc.want, rows)
		}
	}
}
