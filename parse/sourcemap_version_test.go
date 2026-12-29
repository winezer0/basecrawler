package parse

import (
	"fmt"
	"testing"
)

func TestSourceMapRequiresVersionThreeAtEveryLevel(t *testing.T) {
	for _, version := range []string{"0", "2", "4", `"3"`, "null"} {
		t.Run(version, func(t *testing.T) {
			body := []byte(fmt.Sprintf(`{"version":%s,"sources":["a.js"],"sourcesContent":["fetch('/api/untrusted');"],"sections":[{"url":"part.map"}]}`, version))
			if got := FromSourceMap(body); len(got) != 0 {
				t.Fatalf("invalid-version map produced requests: %+v", got)
			}
		})
	}
	body := []byte(`{"version":3,"sections":[{"map":{"version":2,"sources":["a.js"],"sourcesContent":["fetch('/api/untrusted');"]}},{"map":{"version":3,"sources":["b.js"],"sourcesContent":["fetch('/api/valid');"]}}]}`)
	got := FromSourceMap(body)
	if len(got) != 1 || got[0].Raw != "/api/valid" {
		t.Fatalf("valid sibling lost or invalid section admitted: %+v", got)
	}
}
