package goja

import "testing"

func TestDocumentWriteExternalScriptReferences(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{`window.Library || document.write('<script src="../../vendor.js"><\/script>');`, "../../vendor.js"},
		{`document.writeln('<script src="/assets/loader.js?a=1&amp;b=2"></script>');`, "/assets/loader.js?a=1&b=2"},
		{`const markup='<script src="/literal.js"></script>';document.write(markup);`, "/literal.js"},
		{`document.write('<script ', 'src="/split.js"></script>');`, "/split.js"},
		{`document.write('<script src="fallback/vendor.js"></script>');`, "fallback/vendor.js"},
		{`const start='<script src="';document.write(start+'/joined.js'+'"></script>');`, "/joined.js"},
		{`document.write('<script src="/global.js"></script>');function local(document){document.write('<script src="/blocked.js"></script>');}`, "/global.js"},
	} {
		rows, err := Extract([]byte(tc.source))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, row := range rows {
			if row.URL == tc.want && row.Kind == "chunk" && row.Method == "GET" && row.Evidence == "module-load" && row.Conditional {
				found = true
			}
		}
		if !found {
			t.Fatalf("source=%s missing=%s rows=%+v", tc.source, tc.want, rows)
		}
	}
}

func TestDocumentWriteDoesNotGuessOrExecute(t *testing.T) {
	for _, source := range []string{
		`function f(document){document.write('<script src="/blocked.js"></script>');}`,
		`document.write=custom;document.write('<script src="/blocked.js"></script>');`,
		`const escaped=document;escaped.write=custom;document.write('<script src="/blocked.js"></script>');`,
		`Object.assign(document,{write:custom});document.write('<script src="/blocked.js"></script>');`,
		`eval('document.write=custom');document.write('<script src="/blocked.js"></script>');`,
		`if(false)document.write('<script src="/blocked.js"></script>');`,
		`document.write('<script src="/'+unknown+'.js"></script>');`,
		`document.write('<script src="/blocked.js">',unknown);`,
		`document.write('<script src="/blocked.js">');`,
		`document.write('<template><script src="/blocked.js"></script></template>');`,
		`document.write('<noscript><script src="/blocked.js"></script></noscript>');`,
		`document.write('<base href="/other/"><script src="/blocked.js"></script>');`,
		`document.write('<script type="application/json" src="/blocked.js"></script>');`,
		`document.write('<script nomodule src="/blocked.js"></script>');`,
		`document.write('<script>fetch("/blocked.js")</script>');`,
		`document.write('<script src="javascript:/blocked.js"></script>');`,
		`document.write('<script src="data:text/javascript,fetch(1)"></script>');`,
		"document.write(custom`<script src=\"/blocked.js\"></script>`);",
		"const text=custom`<script src=\"/blocked.js\"></script>`;document.write(text);",
		`document.write('<script language="VBScript" src="/blocked.js"></script>');`,
		`document.write(markup);const markup='<script src="/blocked.js"></script>';`,
	} {
		rows, err := Extract([]byte(source))
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.URL == "/blocked.js" && row.Kind == "chunk" {
				t.Fatalf("unproven markup became a script reference: source=%s request=%+v", source, row)
			}
		}
	}
}

func TestDocumentWriteDoesNotWeakenExistingModuleEvidence(t *testing.T) {
	rows, err := Extract([]byte(`document.write('<script src="/shared.js"></script>');import('/shared.js');`))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range rows {
		if row.URL == "/shared.js" && row.Evidence == "module-load" {
			found = true
			if row.Conditional {
				t.Fatalf("unconditional module evidence weakened: %+v", rows)
			}
		}
	}
	if !found {
		t.Fatalf("module evidence missing: %+v", rows)
	}
}
