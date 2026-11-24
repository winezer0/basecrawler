package routeexec

import (
	"errors"
	"testing"
)

func TestBoundClickIsNotStarvedByBackgroundPolling(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];document.querySelector('button').onclick=()=>fetch('/clicked?source=actual');function poll(){setTimeout(poll,3600000);}setTimeout(poll,3600000);`), ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<button>Load</button>`), ExploreInteractions: true})
	if !errors.Is(err, ErrVirtualTimeWindow) {
		t.Fatalf("poll limit must remain explicit: %v", err)
	}
	if len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/clicked?source=actual" {
		t.Fatalf("requests=%+v", got.Requests)
	}
}

func TestUnboundControlWaitsForDelayedHandler(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];setTimeout(()=>{document.querySelector('button').onclick=()=>fetch('/after-bind?page=2');},10);`), ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<button>Load</button>`), ExploreInteractions: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/after-bind?page=2" {
		t.Fatalf("requests=%+v", got.Requests)
	}
}

func TestControlsAreExploredBeforePageNavigation(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];document.querySelector('a').onclick=()=>document.querySelector('button').remove();document.querySelector('button').onclick=()=>fetch('/before-navigation');`), ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<a href='/elsewhere'>Leave</a><button>Load</button>`), ExploreInteractions: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got.Requests {
		if r.Raw == "https://example.test/before-navigation" {
			return
		}
	}
	t.Fatalf("requests=%+v", got.Requests)
}
