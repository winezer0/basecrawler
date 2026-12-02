package parse

import "testing"

func TestRegexMediaHeaderIsNotRelativeURL(t *testing.T) {
	for _, input := range []string{
		`fetch('/api/items', {headers:{'Content-Type':'application/json'}});`,
		`fetch('/api/items', {headers:{Accept:'application/json'}});`,
		`const options={contentType:'application/json'}; fetch('/api/items');`,
		`if(opts.formEncType === 'application/json'){fetch('/api/items');}`,
		`if(contentType !== 'application/json'){fetch('/api/items');}`,
	} {
		got := FromJS(input, DefaultOptions())
		if len(got) != 1 || got[0].Raw != "/api/items" {
			t.Fatalf("input=%s got=%+v", input, got)
		}
	}
	got := FromJS(`const headers={'Content-Type':'application/json'}; fetch('application/json');`, DefaultOptions())
	if len(got) != 1 || got[0].Raw != "application/json" {
		t.Fatalf("real relative request lost: %+v", got)
	}
}
