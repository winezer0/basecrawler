package routeexec

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func TestFlexStretchReadsOnlyRequiredHeightDependencies(t *testing.T) {
	for _, tc := range []struct {
		name, parent, child string
		height, y           int
		pending             bool
	}{
		{"definite", "height:100px", "", 100, 0, false},
		{"margins", "height:100px", "margin-top:5px;margin-bottom:7px", 88, 5, false},
		{"padding", "height:100px", "padding-top:3px;padding-bottom:4px", 100, 0, false},
		{"maximum", "height:100px", "max-height:40px", 40, 0, false},
		{"minimum", "height:100px", "min-height:120px", 120, 0, false},
		{"indefinite", "", "", 0, 0, true},
		{"center", "height:100px;align-items:center", "", 0, 0, true},
		{"self-start", "height:100px", "align-self:flex-start", 0, 0, true},
		{"auto-margin", "height:100px", "margin-top:auto", 0, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			html := `<style>body{margin:0}</style><div style="display:flex;width:300px;` + tc.parent + `"><div id="target" style="width:50px;min-width:0;` + tc.child + `">Unknown font content</div></div>`
			js := fmt.Sprintf(`export const routes=[];const target=document.getElementById("target"),r=target.getBoundingClientRect();if(r.width!==50||r.height!==%d||r.y!==%d)throw Error(JSON.stringify(r));const observer=new IntersectionObserver(entries=>{if(entries.some(e=>e.isIntersecting))fetch("/observed")});observer.observe(target);`, tc.height, tc.y)
			got, err := ExtractByExec([]byte(js), ExecOptions{DocumentHTML: []byte(html)})
			if tc.pending {
				if !errors.Is(err, ErrExecutionPending) || len(got.Requests) != 0 {
					t.Fatalf("required height dependency lost: err=%v requests=%v", err, got.Requests)
				}
				return
			}
			if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/observed" {
				t.Fatalf("err=%v requests=%v", err, got.Requests)
			}
		})
	}
}

func TestObserverCallbackDiagnosticsPreserveIntersectionState(t *testing.T) {
	var states []bool
	var diagnosticErr error
	opts := ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<a id="shown" href="/shown" style="position:fixed;top:0px;left:0px;width:30px;height:20px"></a><a id="hidden" href="/hidden" style="display:none"></a>`), OnRuntimeDiagnostic: func(kind, message string) {
		if kind != "geometry_observation" {
			return
		}
		var event struct {
			Action  string `json:"action"`
			Details struct {
				IsIntersecting bool `json:"isIntersecting"`
			} `json:"details"`
		}
		if err := json.Unmarshal([]byte(message), &event); err != nil {
			diagnosticErr = err
		}
		if event.Action == "callback_dispatch" {
			states = append(states, event.Details.IsIntersecting)
		}
	}}
	got, err := ExtractByExec([]byte(`export const routes=[];const observer=new IntersectionObserver(entries=>{for(const entry of entries)if(entry.isIntersecting)fetch(entry.target.href)});observer.observe(document.getElementById("shown"));observer.observe(document.getElementById("hidden"));`), opts)
	if err != nil || diagnosticErr != nil || len(states) != 2 || !states[0] || states[1] || len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/shown" {
		t.Fatalf("err=%v diagnostic=%v states=%v requests=%v", err, diagnosticErr, states, got.Requests)
	}
}
