package routeexec

import (
	"encoding/json"
	"testing"
)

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
