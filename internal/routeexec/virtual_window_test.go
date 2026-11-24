package routeexec

import (
	"errors"
	"testing"
	"time"
)

func TestVirtualWindowBoundaryAndConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name     string
		window   time.Duration
		delay    string
		deferred bool
	}{
		{"inclusive", 0, "30000", false},
		{"outside", 0, "30001", true},
		{"configured", time.Minute, "60000", false},
		{"hourly", 0, "3600000", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := map[string]int64{}
			got, err := ExtractByExec([]byte(`export const routes=[];setTimeout(()=>fetch('/delayed'),`+tc.delay+`);`), ExecOptions{VirtualTimeWindow: tc.window, OnRuntimeState: func(v map[string]int64) { state = v }})
			if errors.Is(err, ErrVirtualTimeWindow) != tc.deferred || !tc.deferred && err != nil {
				t.Fatalf("err=%v state=%v", err, state)
			}
			want := 1
			if tc.deferred {
				want = 0
			}
			if len(got.Requests) != want {
				t.Fatalf("requests=%v", got.Requests)
			}
			if tc.deferred && (state["window_deferred_timers"] != 1 || state["virtual_clock_ms"] != 0) {
				t.Fatalf("future task was executed or lost: %v", state)
			}
		})
	}
}

func TestFiniteProgressCanExtendWindowButNotMaximum(t *testing.T) {
	// Each callback is distinct, so the hard virtual maximum must still stop it.
	src := []byte(`export const routes=[];function step(n){fetch('/page?n='+n);setTimeout(()=>step(n+1),20000)}setTimeout(()=>step(1),20000);`)
	got, err := ExtractByExec(src, ExecOptions{})
	if !errors.Is(err, ErrVirtualTimeWindow) || len(got.Requests) != 6 || got.Requests[5].Raw != "/page?n=6" {
		t.Fatalf("requests=%v err=%v", got.Requests, err)
	}
}

func TestRecurringTimestampProgressCannotExtendPastMaximum(t *testing.T) {
	src := []byte(`export const routes=[];function poll(){fetch('/poll?now='+Date.now());setTimeout(poll,20000)}setTimeout(poll,20000);setTimeout(()=>fetch('/independent'),25000);`)
	got, err := ExtractByExec(src, ExecOptions{})
	if !errors.Is(err, ErrVirtualTimeWindow) || len(got.Requests) != 7 || got.Requests[1].Raw != "/independent" {
		t.Fatalf("requests=%v err=%v", got.Requests, err)
	}
}

func TestFiniteClosureProgressMayContinueAcrossInitialWindow(t *testing.T) {
	for _, source := range []string{
		`let n=0;function step(){fetch('/page?n='+ ++n);if(n<3)setTimeout(step,20000)}setTimeout(step,20000);`,
		`let n=0;const id=setInterval(()=>{fetch('/page?n='+ ++n);if(n===3)clearInterval(id)},20000);`,
	} {
		got, err := ExtractByExec([]byte(`export const routes=[];`+source), ExecOptions{})
		if err != nil || len(got.Requests) != 3 || got.Requests[2].Raw != "/page?n=3" {
			t.Fatalf("finite progress lost: requests=%v err=%v", got.Requests, err)
		}
	}
}

func TestResponseDerivedFiniteTimerCanExtendWindow(t *testing.T) {
	opts := ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<main></main>`), HTTPResponses: map[string]HTTPResponse{
		ResponseKey("GET", "https://example.test/input", nil): {Status: 200, Body: []byte(`{"delay":60000,"path":"derived"}`)},
	}}
	src := []byte(`export const routes=[];fetch('/input').then(r=>r.json()).then(data=>setTimeout(()=>fetch('/'+data.path),data.delay));`)
	got, err := ExtractByExec(src, opts)
	if err != nil || len(got.Requests) != 2 || got.Requests[1].Raw != "https://example.test/derived" {
		t.Fatalf("requests=%v err=%v", got.Requests, err)
	}
}

func TestUnproductivePollDoesNotStarveIndependentTimer(t *testing.T) {
	src := []byte(`export const routes=[];function poll(){fetch('/poll');setTimeout(poll,1)}setTimeout(poll,1);setTimeout(()=>fetch('/finite?at='+Date.now()),30000);`)
	got, err := ExtractByExec(src, ExecOptions{TimeOrigin: time.UnixMilli(1700000000000)})
	if !errors.Is(err, ErrVirtualTimeWindow) || len(got.Requests) != 2 || got.Requests[1].Raw != "/finite?at=1700000030000" {
		t.Fatalf("finite timer starved: requests=%v err=%v", got.Requests, err)
	}
}
