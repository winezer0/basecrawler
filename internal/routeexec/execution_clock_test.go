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
	if !errors.Is(err, ErrTaskLimit) || len(got.Requests) != 2 || got.Requests[1].Raw != "/late-finite" {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestFiniteTimersUsingClosureStateAreNotDeferred(t *testing.T) {
	for _, source := range []string{
		`let page=0;function next(){fetch('/page?n='+ ++page);if(page<3)setTimeout(next,10)}setTimeout(next,10);`,
		`let page=0;const id=setInterval(()=>{fetch('/page?n='+ ++page);if(page===3)clearInterval(id)},10);`,
	} {
		got, err := ExtractByExec([]byte(`export const routes=[];`+source), ExecOptions{})
		if err != nil || len(got.Requests) != 3 || got.Requests[2].Raw != "/page?n=3" {
			t.Fatalf("finite closure work lost: requests=%+v err=%v", got.Requests, err)
		}
	}
}

func TestRepeatedTimersYieldOnlyForMissingResponseInput(t *testing.T) {
	src := []byte(`export const routes=[];async function poll(){setTimeout(poll,10);await (await fetch('/input')).json()}setTimeout(poll,10);setTimeout(()=>fetch('/independent'),100);`)
	state := map[string]int64{}
	got, err := ExtractByExec(src, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<main></main>`), OnRuntimeState: func(v map[string]int64) { state = v }})
	if !errors.Is(err, ErrResponsePending) || !errors.Is(err, ErrRecurringTasks) || state["pending_fetch_reads"] != 1 || len(got.Requests) != 2 {
		t.Fatalf("requests=%+v state=%v err=%v", got.Requests, state, err)
	}
}

func TestUnconsumedFetchDoesNotCreateResponseReadDependency(t *testing.T) {
	var waiting []string
	got, err := ExtractByExec([]byte(`export const routes=[];fetch('/sent-without-read');fetch('/awaited').then(r=>r.json());`), ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<main></main>`), OnResponseDependency: func(key string) { waiting = append(waiting, key) }})
	if !errors.Is(err, ErrResponsePending) || len(got.Requests) != 2 || len(waiting) != 1 || waiting[0] != ResponseKey("GET", "https://example.test/awaited", nil) {
		t.Fatalf("requests=%+v waiting=%v err=%v", got.Requests, waiting, err)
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
