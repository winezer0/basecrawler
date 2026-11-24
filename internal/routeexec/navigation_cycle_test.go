package routeexec

import "testing"

func TestRemountedNavigationDoesNotCycleAcrossRoutes(t *testing.T) {
	source := []byte(`export const routes=[];let turns=0;function render(next){document.body.innerHTML='<a href="'+next+'">Next</a>';document.querySelector('a').onclick=()=>{turns++;history.pushState({},'',next);render(next==='/second'?'/first':'/second')}}render('/second');setTimeout(()=>fetch('/turns-'+turns),10);`)
	got, err := ExtractByExec(source, ExecOptions{DocumentURL: "https://example.test/first", DocumentHTML: []byte(`<main></main>`), ExploreInteractions: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range got.Requests {
		if request.Raw == "https://example.test/turns-2" {
			return
		}
	}
	t.Fatalf("navigation cycle not stopped: %+v", got.Requests)
}

func TestVisitedHrefDoesNotSuppressDifferentAction(t *testing.T) {
	source := []byte(`export const routes=[];document.querySelector('a').onclick=()=>{history.pushState({},'','/visited');document.body.innerHTML='<a href="/visited" data-item="one">One</a><a href="/visited" data-item="two">Two</a>';for(const n of document.querySelectorAll('a'))n.onclick=e=>{e.preventDefault();fetch('/action?item='+n.dataset.item)}};`)
	got, err := ExtractByExec(source, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<a href="/visited">Navigate</a>`), ExploreInteractions: true})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, request := range got.Requests {
		found[request.Raw] = true
	}
	if !found["https://example.test/action?item=one"] || !found["https://example.test/action?item=two"] {
		t.Fatalf("visited URL suppressed independent actions: %+v", got.Requests)
	}
}

func TestSameHrefControlsRemainDistinctWithoutNavigation(t *testing.T) {
	source := []byte(`export const routes=[];history.replaceState({},'',location.href);for(const node of document.querySelectorAll('a'))node.onclick=event=>{event.preventDefault();fetch('/action?item='+node.dataset.item)};`)
	got, err := ExtractByExec(source, ExecOptions{DocumentURL: "https://example.test/", DocumentHTML: []byte(`<a href="/" data-item="one">One</a><a href="/" data-item="two">Two</a>`), ExploreInteractions: true})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, request := range got.Requests {
		found[request.Raw] = true
	}
	if !found["https://example.test/action?item=one"] || !found["https://example.test/action?item=two"] {
		t.Fatalf("same href controls lost: %+v", got.Requests)
	}
}
