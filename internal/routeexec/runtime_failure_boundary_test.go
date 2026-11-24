package routeexec

import (
	"errors"
	"strings"
	"testing"
)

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
