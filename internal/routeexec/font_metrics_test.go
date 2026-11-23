package routeexec

import (
	"errors"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
)

func TestIntrinsicTextUsesObservedFont(t *testing.T) {
	html := `<style>@font-face{font-family:Observed;src:url('/font.ttf')}body{margin:0}.text{font-family:Observed;font-kerning:none;font-variant-ligatures:none;line-height:20px}#grid{display:grid;width:300px;grid-template-columns:auto 1fr;gap:10px}</style><div id="grid"><div class="text">WWW</div><div id="target" class="text">iii</div></div>`
	js := `export const routes=[];const r=document.getElementById('target').getBoundingClientRect();if(r.height!==20||r.x<=30||r.x>=70||r.width!==300-r.x)throw Error(JSON.stringify(r));fetch('/font-measured');`
	opts := ExecOptions{DocumentURL: "https://example.test/docs", DocumentHTML: []byte(html), HTTPResponses: map[string]HTTPResponse{ResponseKey("GET", "https://example.test/font.ttf", nil): {URL: "https://example.test/font.ttf", Status: 200, Body: goregular.TTF}}}
	got, err := ExtractByExec([]byte(js), opts)
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
	for _, scenario := range []string{"missing", "invalid-font", "complex-shaping", "normal-kerning"} {
		t.Run(scenario, func(t *testing.T) {
			current := opts
			current.HTTPResponses = map[string]HTTPResponse{}
			for key, value := range opts.HTTPResponses {
				current.HTTPResponses[key] = value
			}
			switch scenario {
			case "missing":
				current.HTTPResponses = nil
			case "invalid-font":
				for key, value := range current.HTTPResponses {
					value.Body = []byte("not a font")
					current.HTTPResponses[key] = value
				}
			case "complex-shaping":
				current.DocumentHTML = []byte(strings.Replace(html, "WWW", "&#x4e2d;", 1))
			case "normal-kerning":
				current.DocumentHTML = []byte(strings.Replace(html, "font-kerning:none", "font-kerning:auto", 1))
			}
			got, err := ExtractByExec([]byte(js), current)
			if !errors.Is(err, ErrExecutionPending) {
				t.Fatalf("expected unknown metrics: %v", err)
			}
			for _, request := range got.Requests {
				if strings.Contains(request.Raw, "font-measured") {
					t.Fatal("fabricated font metrics")
				}
			}
		})
	}
}

func TestLayoutDiagnosticsIdentifyObservedCSS(t *testing.T) {
	var diagnostics []string
	_, err := ExtractByExec([]byte(`export const routes=[];document.getElementById('target').getBoundingClientRect();`), ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<link rel="stylesheet" href="/layout.css"><div class="grid"><div id="target">Unknown font</div></div>`), Stylesheets: map[string][]byte{"https://example.test/layout.css": []byte(`.grid{display:grid;grid-template-columns:auto 1fr}`)}, OnRuntimeDiagnostic: func(kind, message string) {
		if kind == "layout_dependency" {
			diagnostics = append(diagnostics, message)
		}
	}})
	if !errors.Is(err, ErrExecutionPending) {
		t.Fatalf("error=%v", err)
	}
	if len(diagnostics) == 0 || !strings.Contains(diagnostics[0], "https://example.test/layout.css") || !strings.Contains(diagnostics[0], "grid-template-columns") || !strings.Contains(diagnostics[0], "min-content width") {
		t.Fatalf("diagnostics=%v", diagnostics)
	}
}
