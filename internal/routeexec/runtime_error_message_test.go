package routeexec

import (
	"errors"
	"strings"
	"testing"
)

func TestReportedErrorWithEmptyStackPreservesMessage(t *testing.T) {
	var message string
	got, err := ExtractByExec([]byte(`export const routes=[];const error=new Error("hydration failed before sidebar");error.stack="";reportError(error);setTimeout(()=>fetch("/later"),0);`), ExecOptions{DocumentHTML: []byte(`<main></main>`), OnRuntimeDiagnostic: func(kind, text string) {
		if kind == "reportError" {
			message = text
		}
	}})
	if !errors.Is(err, ErrReportedRuntime) || !strings.Contains(message, "hydration failed before sidebar") || len(got.Requests) != 1 {
		t.Fatalf("err=%v diagnostic=%q requests=%v", err, message, got.Requests)
	}
}

func TestReportedFailureDoesNotMaskThrownOrUnhandledFailure(t *testing.T) {
	for _, source := range []string{
		`setTimeout(()=>{throw Error("actual task throw")},0);`,
		`Promise.reject(Error("actual unhandled rejection"));`,
	} {
		got, err := ExtractByExec([]byte(`export const routes=[];reportError(Error("notification"));`+source+`setTimeout(()=>fetch("/should-not-run"),0);`), ExecOptions{DocumentHTML: []byte(`<main></main>`)})
		if err == nil || len(got.Requests) != 0 {
			t.Fatalf("actual failure lost: err=%v requests=%v", err, got.Requests)
		}
	}
}
