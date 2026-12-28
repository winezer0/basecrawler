package jsext

import "testing"

func TestSourceMapCommentsLexicalBoundaries(t *testing.T) {
	cases := []struct {
		name, source string
		count        int
	}{
		{"line suffix", "let x=1; //# sourceMappingURL=a.map", 1},
		{"block", "/*# sourceMappingURL=a.map */", 1},
		{"string", `let x="//# sourceMappingURL=a.map";`, 0},
		{"template", "let x=`\n//# sourceMappingURL=a.map\n`;", 0},
		{"regex", `let x=/sourceMappingURL=a.map/;`, 0},
		{"ordinary comment", "// text sourceMappingURL=a.map", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SourceMapComments([]byte(tc.source))
			if len(got) != tc.count {
				t.Fatalf("comments=%+v", got)
			}
			if tc.count == 1 && got[0].URL != "a.map" {
				t.Fatalf("URL=%q", got[0].URL)
			}
		})
	}
}
