package routeexec

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestGeometryReadsPreserveOnlyActualTextDependencies(t *testing.T) {
	for _, test := range []struct {
		name, html string
		pending    bool
	}{
		{"normal-flow-unsupported", `<div id="target" style="width:100px;height:20px"></div><div>Unmeasured text</div>`, true},
		{"fixed-target-independent", `<div>Unmeasured text</div><div id="target" style="position:fixed;left:0px;top:0px;width:100px;height:20px"></div>`, false},
		{"preceding-text-required", `<div>Unmeasured text</div><div id="target" style="width:100px;height:20px"></div>`, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var diagnostics []map[string]any
			opts := ExecOptions{DocumentHTML: []byte(`<style>body{margin:0}</style>` + test.html), OnRuntimeDiagnostic: func(kind, message string) {
				if kind == "layout_dependency" {
					var row map[string]any
					if err := json.Unmarshal([]byte(message), &row); err != nil {
						t.Fatal(err)
					}
					diagnostics = append(diagnostics, row)
				}
			}}
			got, err := ExtractByExec([]byte(`export const routes=[];const box=document.getElementById("target").getBoundingClientRect();if(box.width!==100||box.height!==20)throw Error("wrong dimensions");fetch("/computed");`), opts)
			if test.pending {
				if !errors.Is(err, ErrExecutionPending) || len(got.Requests) != 0 || len(diagnostics) == 0 {
					t.Fatalf("err=%v requests=%v diagnostics=%v", err, got.Requests, diagnostics)
				}
				read := diagnostics[len(diagnostics)-1]["geometry_read"].(map[string]any)
				if read["target"].(map[string]any)["id"] != "target" || read["stack"] != nil || diagnostics[len(diagnostics)-1]["dependencies"] != nil || diagnostics[len(diagnostics)-1]["call_stack"] != nil {
					t.Fatalf("missing direct read context: %v", read)
				}
			} else if err != nil || len(got.Requests) != 1 || len(diagnostics) != 0 {
				t.Fatalf("err=%v requests=%v diagnostics=%v", err, got.Requests, diagnostics)
			}
		})
	}
}

func TestBlockedObservationDoesNotSuppressIndependentTarget(t *testing.T) {
	var observations []string
	opts := ExecOptions{DocumentHTML: []byte(`<style>body{margin:0}</style><div>Unmeasured text</div><div id="blocked" style="width:100px;height:20px"></div><div id="independent" style="position:fixed;left:0px;top:0px;width:100px;height:20px"></div>`), OnRuntimeDiagnostic: func(kind, message string) {
		if kind == "geometry_observation" {
			var event struct {
				Action string `json:"action"`
			}
			if err := json.Unmarshal([]byte(message), &event); err != nil {
				t.Fatal(err)
			}
			if event.Action == "observe" {
				observations = append(observations, message)
			}
		}
	}}
	got, err := ExtractByExec([]byte(`export const routes=[];const observer=new IntersectionObserver(entries=>{for(const entry of entries)if(entry.isIntersecting)fetch("/observed/"+entry.target.id)});observer.observe(document.getElementById("blocked"));observer.observe(document.getElementById("independent"));`), opts)
	if !errors.Is(err, ErrExecutionPending) || len(got.Requests) != 1 || got.Requests[0].Raw != "/observed/independent" || len(observations) != 2 {
		t.Fatalf("err=%v requests=%v observations=%v", err, got.Requests, observations)
	}
}
