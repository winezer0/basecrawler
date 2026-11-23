package routeexec

import (
	"errors"
	"strings"
	"testing"
)

func TestExecutionReportsUnhandledPromiseFailure(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];fetch("/reached");Promise.resolve().then(()=>{throw Error("real-async-failure");});`), ExecOptions{})
	if err == nil || !strings.Contains(err.Error(), "real-async-failure") || len(got.Requests) != 1 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestExecutionDoesNotReportHandledPromiseFailure(t *testing.T) {
	_, err := ExtractByExec([]byte(`export const routes=[];Promise.reject(Error("handled")).catch(()=>{});`), ExecOptions{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestExecutionReportsPendingStreamInput(t *testing.T) {
	_, err := ExtractByExec([]byte(`export const routes=[];new ReadableStream().getReader().read();`), ExecOptions{})
	if !errors.Is(err, ErrExecutionPending) {
		t.Fatalf("expected pending input, got %v", err)
	}
}
