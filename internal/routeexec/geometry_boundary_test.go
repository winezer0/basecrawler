package routeexec

import (
	"errors"
	"strings"
	"testing"
)

func TestGeometryPendingPreservesRealErrors(t *testing.T) {
	for _, js := range []string{`document.getElementById('target').getBoundingClientRect();`, `try{document.getElementById('target').getBoundingClientRect();}catch(error){reportError(error);}`, `Promise.resolve().then(()=>document.getElementById('target').getBoundingClientRect());`} {
		_, err := ExtractByExec([]byte(`export const routes=[];`+js), ExecOptions{DocumentHTML: []byte(`<div id="target">Unknown metrics</div>`)})
		if !errors.Is(err, ErrExecutionPending) {
			t.Fatalf("expected pending, got %v", err)
		}
	}
	_, err := ExtractByExec([]byte(`export const routes=[];reportError(new Error('virtual geometry unavailable: application failure'));`), ExecOptions{DocumentHTML: []byte(`<div></div>`)})
	if !errors.Is(err, ErrReportedRuntime) || errors.Is(err, ErrExecutionPending) {
		t.Fatalf("real error masked: %v", err)
	}
}

func TestFlowGeometryUnknownDoesNotFabricateBoxes(t *testing.T) {
	for _, html := range []string{`<div id="target">Unmeasured text</div>`, `<div style="display:flex;flex-wrap:wrap"><div id="target"></div></div>`, `<div style="display:grid;grid-template-columns:1fr 1fr"><div id="target">Unknown font</div></div>`, `<div style="height:20px;margin-top:10px"></div><div id="target"></div>`} {
		got, err := ExtractByExec([]byte(`export const routes=[];document.getElementById('target').getBoundingClientRect();fetch('/wrong');`), ExecOptions{DocumentHTML: []byte(`<style>body{margin:0}</style>` + html)})
		if err == nil || !strings.Contains(err.Error(), "virtual geometry unavailable") || len(got.Requests) != 0 {
			t.Fatalf("requests=%+v err=%v", got.Requests, err)
		}
	}
}

func TestObservedFetchWaitsWithoutInventingResponse(t *testing.T) {
	for _, js := range []string{`fetch('/observed').then(response=>{fetch('/fabricated');return response.json();}).then(()=>fetch('/also-wrong'));`, `(async()=>{await fetch('/observed');fetch('/fabricated');})();`} {
		got, err := ExtractByExec([]byte(`export const routes=[];`+js), ExecOptions{DocumentHTML: []byte(`<div></div>`)})
		if !errors.Is(err, ErrExecutionPending) || len(got.Requests) != 1 || got.Requests[0].Raw != "/observed" {
			t.Fatalf("requests=%+v err=%v", got.Requests, err)
		}
	}
}
