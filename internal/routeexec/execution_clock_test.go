package routeexec

import (
	"errors"
	"testing"
	"time"
)

func TestReplayClockIsStableAndTimersAdvance(t *testing.T) {
	opts := ExecOptions{TimeOrigin: time.UnixMilli(1700000000000)}
	src := []byte(`export const routes=[];fetch('/clock?now='+Date.now());setTimeout(()=>fetch('/clock?later='+Date.now()),25);`)
	for i := 0; i < 2; i++ {
		got, err := ExtractByExec(src, opts)
		if err != nil || len(got.Requests) != 2 || got.Requests[0].Raw != "/clock?now=1700000000000" || got.Requests[1].Raw != "/clock?later=1700000000025" {
			t.Fatalf("replay %d requests=%+v err=%v", i, got.Requests, err)
		}
	}
}

func TestRecurringTimerDoesNotBlockIndependentFiniteWork(t *testing.T) {
	src := []byte(`export const routes=[];function poll(){fetch('/poll');setTimeout(poll,10)}setTimeout(poll,10);setTimeout(()=>fetch('/late-finite'),100);`)
	got, err := ExtractByExec(src, ExecOptions{})
	if !errors.Is(err, ErrRecurringTasks) || len(got.Requests) != 2 || got.Requests[1].Raw != "/late-finite" {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestPrescheduledSameCallbackIsFinite(t *testing.T) {
	src := []byte(`export const routes=[];function visit(n){fetch('/page-'+n)}setTimeout(visit,10,1);setTimeout(visit,20,2);`)
	got, err := ExtractByExec(src, ExecOptions{})
	if err != nil || len(got.Requests) != 2 {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestRecursiveTimerWithChangingArgumentsContinues(t *testing.T) {
	src := []byte(`export const routes=[];function visit(n){fetch('/page-'+n);if(n<3)setTimeout(visit,10,n+1)}setTimeout(visit,10,1);`)
	got, err := ExtractByExec(src, ExecOptions{})
	if err != nil || len(got.Requests) != 3 {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}
