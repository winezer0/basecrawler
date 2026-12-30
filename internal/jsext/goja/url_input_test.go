package goja

import (
	"testing"

	"github.com/winezer0/basecrawler/internal/jsext"
)

func TestStaticURLInputs(t *testing.T) {
	tests := []struct {
		name, src, want string
		template        bool
	}{
		{"same origin", `const target=new URL('/api/detail',location.origin);target.searchParams.set('itemId','x');fetch(target);`, "/api/detail?itemId=x", false},
		{"set", `const target=new URL('https://example.test/api/detail');target.searchParams.set('itemId','item-01');fetch(target);`, "https://example.test/api/detail?itemId=item-01", false},
		{"root slash", `const target=new URL('https://example.test');target.searchParams.set('itemId','item-01');fetch(target);`, "https://example.test/?itemId=item-01", false},
		{"relative known base", `const target=new URL('/api/detail','https://example.test/ui/');target.searchParams.set('itemId','item-01');fetch(target);`, "https://example.test/api/detail?itemId=item-01", false},
		{"order and duplicates", `const target=new URL('https://example.test/api/detail?keep=one%20two~&tag=old&tag=second&tail=z');target.searchParams.set('tag','a+b');target.searchParams.append('tag','one two');target.searchParams.set('page',2);fetch(target.href);`, "https://example.test/api/detail?keep=one+two%7E&tag=a%2Bb&tail=z&tag=one+two&page=2", false},
		{"unicode", `const target=new URL('https://example.test/api/detail');target.searchParams.set('q','\u96ea *~');fetch(target);`, "https://example.test/api/detail?q=%E9%9B%AA+*%7E", false},
		{"preserve original no mutation", `const target=new URL('https://example.test/api/detail?q=a%20b~');fetch(target);`, "https://example.test/api/detail?q=a%20b~", false},
		{"unknown value", `const target=new URL('https://example.test/api/detail');target.searchParams.set('itemId',unknown);fetch(target);`, "https://example.test/api/detail?itemId=EXPR", true},
		{"unknown then overwritten", `const target=new URL('https://example.test/api/detail');target.searchParams.set('itemId',unknown);target.searchParams.set('itemId','known');fetch(target);`, "https://example.test/api/detail?itemId=known", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, err := Extract([]byte(tt.src))
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, r := range rows {
				if r.Evidence != jsext.EvidenceCall || r.Method != "GET" {
					continue
				}
				found = true
				if r.URL != tt.want || (r.Confidence == jsext.Template) != tt.template || len(r.QueryParams) == 0 {
					t.Fatalf("request=%+v want=%s", r, tt.want)
				}
			}
			if !found {
				t.Fatalf("missing request: %+v", rows)
			}
		})
	}
}

func TestUnprovenURLInputsDoNotUseStaleConstructorURL(t *testing.T) {
	tests := []string{
		`const target=new URL('https://example.test/api/detail');if(flag)target.searchParams.append('itemId','x');fetch(target);`,
		`const target=new URL('https://example.test/api/detail');target.searchParams.append(key,'x');fetch(target);`,
		`const target=new URL('https://example.test/api/detail');const alias=target;alias.searchParams.append('itemId','x');fetch(target);`,
		`const target=new URL('https://example.test/api/detail');consume(target);target.searchParams.set('itemId','x');fetch(target);`,
		`let target=new URL('https://example.test/api/detail');target=unknown;target.searchParams.set('itemId','x');fetch(target);`,
		`function send(URL){const target=new URL('https://example.test/api/detail');target.searchParams.set('itemId','x');fetch(target);}`,
		`function send(fetch){const target=new URL('https://example.test/api/detail');target.searchParams.set('itemId','x');fetch(target);}`,
		`const target=new URL('https://example.test/api/detail','invalid');target.searchParams.set('itemId','x');fetch(target);`,
		`const target=new URL('https://example.test/api/detail');target.searchParams.delete('itemId');fetch(target);`,
		`URL.prototype.searchParams=custom;const target=new URL('https://example.test/api/detail');target.searchParams.set('itemId','x');fetch(target);`,
		`const target=new URL('https://example.test/api/detail');target.searchParams.set('itemId','x');flag&&fetch(target);`,
		`const target=new URL('https://example.test/api/detail');target.searchParams.set('itemId','x');fetch(target);consume({target});`,
	}
	for _, src := range tests {
		rows, err := Extract([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.Method != "" && r.Evidence == jsext.EvidenceCall && r.URL != "" {
				t.Fatalf("unproven request=%+v source=%s", r, src)
			}
		}
	}
}
