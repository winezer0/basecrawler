package routeexec

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestTextDiagnosticsRetainEveryUnsupportedInput(t *testing.T) {
	var messages []string
	html := `<link rel="stylesheet" href="/text.css"><h1 id="target" class="title">Actual text</h1>`
	css := `body{margin:0}.title{margin:0;font-family:ActualFont;font-size:1.75em;font-weight:600;font-style:italic;font-kerning:auto;font-variant-ligatures:normal;letter-spacing:1px;word-spacing:2px;line-height:normal}`
	got, err := ExtractByExec([]byte(`export const routes=[];document.getElementById('target').getBoundingClientRect();fetch('/incorrect');`), ExecOptions{DocumentURL: "https://example.test/docs", DocumentHTML: []byte(html), Stylesheets: map[string][]byte{"https://example.test/text.css": []byte(css)}, OnRuntimeDiagnostic: func(kind, message string) {
		if kind == "layout_dependency" {
			messages = append(messages, message)
		}
	}})
	if !errors.Is(err, ErrExecutionPending) || len(got.Requests) != 0 {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
	if len(messages) == 0 {
		t.Fatal("missing text diagnostic")
	}
	var diagnostic struct {
		Details struct {
			Inputs   map[string]string
			Blockers []struct{ Code string }
		}
		Dependencies []struct {
			ID, Phase string
			Styles    map[string]struct{ Rule struct{ Source string } }
		}
	}
	if err = json.Unmarshal([]byte(messages[len(messages)-1]), &diagnostic); err != nil {
		t.Fatal(err)
	}
	codes := map[string]bool{}
	for _, item := range diagnostic.Details.Blockers {
		codes[item.Code] = true
	}
	for _, code := range []string{"font_kerning", "font_variant_ligatures", "font_weight", "font_style", "letter_spacing", "word_spacing", "font_size_unit", "normal_line_height"} {
		if !codes[code] {
			t.Errorf("missing %s: %v", code, codes)
		}
	}
	if diagnostic.Details.Inputs["font-family"] != "ActualFont" {
		t.Fatal("font context lost")
	}
	found := false
	for _, node := range diagnostic.Dependencies {
		if node.ID == "target" && node.Phase == "text metrics" && node.Styles["font-kerning"].Rule.Source == "https://example.test/text.css" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing node or CSS provenance: %v", messages)
	}
}

func TestIndependentRuntimeFailuresSurviveLayoutPending(t *testing.T) {
	for _, source := range []string{
		`try{document.getElementById('target').getBoundingClientRect()}catch(error){reportError(error)}reportError(new Error('independent-component-failure'));`,
		`Promise.reject((()=>{try{document.getElementById('target').getBoundingClientRect()}catch(error){return error}})());Promise.reject(new Error('independent-component-failure'));`,
	} {
		t.Run(source[:12], func(t *testing.T) {
			snapshot := ""
			_, err := ExtractByExec([]byte(`export const routes=[];`+source+`Promise.reject(new Error('handled-only')).catch(()=>{});`), ExecOptions{DocumentHTML: []byte(`<div id="target">Unknown metrics</div>`), OnRuntimeDiagnostic: func(kind, message string) {
				if kind == "runtime_failures" {
					snapshot = message
				}
			}})
			if !errors.Is(err, ErrReportedRuntime) || errors.Is(err, ErrExecutionPending) {
				t.Fatalf("independent runtime failure masked: %v", err)
			}
			if !strings.Contains(snapshot, "independent-component-failure") || !strings.Contains(snapshot, `"geometry_pending":true`) || strings.Contains(snapshot, "handled-only") {
				t.Fatalf("snapshot=%s", snapshot)
			}
		})
	}
}
