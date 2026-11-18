package parse

import "testing"

func TestCurrentDocumentFormActions(t *testing.T) {
	for _, action := range []string{``, `action=""`, `action="   "`} {
		for _, method := range []string{"get", "post"} {
			doc := parseHTML(t, `<form `+action+` method="`+method+`"><input name="q"></form>`)
			got := FromHTML(doc, DefaultOptions())
			if len(got) != 1 || got[0].Raw != "" || len(got[0].Params) != 1 || got[0].Params[0] != "q" {
				t.Fatalf("action=%q method=%s: %+v", action, method, got)
			}
		}
	}
}
