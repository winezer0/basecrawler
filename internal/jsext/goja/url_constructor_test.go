package goja

import (
	"fmt"
	"testing"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsext"
)

func TestURLConstructorInlineAndVariableHaveSameContract(t *testing.T) {
	for _, origin := range []string{"location.origin", "window.location.origin", "globalThis.location.origin", "self.location.origin", "document.location.origin"} {
		for _, variable := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/variable=%t", origin, variable), func(t *testing.T) {
				constructor := fmt.Sprintf(`new URL('/api/items?q=blue',%s)`, origin)
				source := `fetch(` + constructor + `,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({query:'blue'})});`
				if variable {
					source = `const target=` + constructor + `;fetch(target,{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({query:'blue'})});`
				}
				rows, err := Extract([]byte(source))
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, r := range rows {
					if r.Evidence != jsext.EvidenceCall {
						continue
					}
					found = true
					if r.URL != "/api/items?q=blue" || r.Method != "POST" || r.Kind != base.KindDocumentOrigin || r.Confidence != jsext.Certain ||
						len(r.QueryParams) != 1 || r.QueryParams[0] != "q" || len(r.JSONBodyParams) != 1 || r.JSONBodyParams[0] != "query" ||
						r.Headers["Content-Type"] != "application/json" || r.StaticRequestBody == nil || *r.StaticRequestBody != `{"query":"blue"}` {
						t.Fatalf("contract lost: %+v", r)
					}
				}
				if !found {
					t.Fatal("missing constructor request")
				}
			})
		}
	}
}

func TestURLConstructorUnknownOriginRemainsClue(t *testing.T) {
	for _, source := range []string{
		`fetch(new URL('/api/items',unknownOrigin));`,
		`const target=new URL('/api/items',unknownOrigin);fetch(target);`,
		`function f(location){const target=new URL('/api/items',location.origin);fetch(target);}`,
		`function f(window){fetch(new URL('/api/items',window.location.origin));}`,
		`location=unknown;const target=new URL('/api/items',location.origin);fetch(target);`,
		`Object.defineProperty(location,'origin',{value:unknown});fetch(new URL('/api/items',location.origin));`,
	} {
		rows, err := Extract([]byte(source))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, r := range rows {
			if r.Evidence == jsext.EvidenceCall {
				found = true
				if r.Confidence != "clue" || r.Kind != base.KindUnresolvedOrigin {
					t.Fatalf("unproven origin promoted: %+v source=%s", r, source)
				}
			}
		}
		if !found && source != `location=unknown;const target=new URL('/api/items',location.origin);fetch(target);` && source != `Object.defineProperty(location,'origin',{value:unknown});fetch(new URL('/api/items',location.origin));` {
			t.Fatalf("unresolved path evidence lost: %+v source=%s", rows, source)
		}
	}
}

func TestInvalidOrEscapedURLConstructorsDoNotProveRequest(t *testing.T) {
	for _, source := range []string{
		`fetch(new URL('/api/items'));`,
		`fetch(new URL('/api/items','invalid'));`,
		`fetch(new URL('/api/items','//other.test/base'));`,
		`function f(URL){fetch(new URL('/api/items',location.origin));}`,
		`const target=new URL('/api/items',location.origin);consume(target);fetch(target);`,
		`let target=new URL('/api/items',location.origin);target=other;fetch(target);`,
		`const target=new URL('/api/items',location.origin);const alias=target;fetch(alias);`,
		`const target=new URL('/api/items',location.origin);console.log(target);`,
		`const target=new URL('/api/items',location.origin);target.href=unknown;fetch(target);`,
		`globalThis['URL']=custom;fetch(new URL('/api/items',location.origin));`,
		`globalThis[property]=custom;fetch(new URL('/api/items',location.origin));`,
		`const alias=window;alias.URL=custom;fetch(new URL('/api/items',location.origin));`,
	} {
		rows, err := Extract([]byte(source))
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.Evidence == jsext.EvidenceCall && r.Confidence != "clue" && r.Confidence != jsext.Template {
				t.Fatalf("unproven constructor request: %+v source=%s", r, source)
			}
		}
	}
}

func TestApplicationGlobalsDoNotInvalidateURLConstructor(t *testing.T) {
	for _, source := range []string{
		`window.appReady=true;fetch(new URL('/api/items',location.origin));`,
		`globalThis['appReady']=true;const target=new URL('/api/items',location.origin);fetch(target);`,
	} {
		rows, err := Extract([]byte(source))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, r := range rows {
			found = found || r.URL == "/api/items" && r.Method == "GET" && r.Kind == base.KindDocumentOrigin && r.Confidence == jsext.Certain
		}
		if !found {
			t.Fatalf("unrelated application global suppressed request: %+v", rows)
		}
	}
}
