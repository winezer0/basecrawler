package routeexec

import (
	"errors"
	"strings"
	"testing"
)

func TestFlowGeometryDeterminateLayouts(t *testing.T) {
	for _, test := range []struct{ name, html, assert string }{
		{"block", `<div style="height:100px"></div><div id="target" style="width:50%;height:20px"></div>`, `r.x===0&&r.y===100&&r.width===640&&r.height===20`},
		{"contents", `<div style="display:contents;margin:40px"><div style="height:100px"></div><div id="target" style="width:100px;height:20px"></div></div>`, `r.x===0&&r.y===100&&r.width===100&&r.height===20`},
		{"relative", `<div style="height:100px"></div><div id="target" style="position:relative;top:20px;left:5px;width:100px;height:20px"></div>`, `r.x===5&&r.y===120&&r.width===100&&r.height===20`},
		{"padding-border", `<div id="target" style="width:100px;height:20px;padding:2px;border:1px solid"></div>`, `r.width===106&&r.height===26`},
		{"flex", `<div style="display:flex;align-items:flex-start;gap:5px;width:300px"><div style="flex-shrink:0;width:50px;height:20px"></div><div id="target" style="flex-shrink:0;width:30px;height:20px"></div></div>`, `r.x===55&&r.y===0&&r.width===30&&r.height===20`},
		{"grid", `<div style="display:grid;grid-template-columns:60px 70px;grid-template-rows:30px;column-gap:10px"><div></div><div id="target"></div></div>`, `r.x===70&&r.y===0&&r.width===70&&r.height===30`},
		{"grid-fraction-auto-row", `<div style="display:grid;width:300px;grid-template-columns:repeat(2,minmax(0,1fr));column-gap:10px"><div style="height:20px"></div><div id="target" style="height:40px"></div></div>`, `r.x===155&&r.width===145&&r.height===40`},
		{"implicit-grid", `<div style="display:grid;width:300px"><div style="height:20px"></div><div id="target" style="height:40px"></div></div>`, `r.x===0&&r.y===20&&r.width===300&&r.height===40`},
		{"intrinsic-fraction", `<div style="display:grid;width:300px;grid-template-columns:1fr 1fr;gap:10px"><div style="width:200px;height:20px"></div><div id="target" style="height:30px"></div></div>`, `r.x===210&&r.width===90&&r.height===30`},
		{"intrinsic-auto", `<div style="display:grid;width:300px;grid-template-columns:auto auto;gap:10px"><div style="width:100px;height:20px"></div><div id="target" style="height:30px"></div></div>`, `r.x===205&&r.width===95&&r.height===30`},
		{"intrinsic-auto-margin", `<div style="display:grid;width:300px;grid-template-columns:auto 1fr;gap:10px"><div style="height:20px"><div style="width:100px;margin-inline:auto"></div></div><div id="target" style="height:30px"></div></div>`, `r.x===110&&r.width===190&&r.height===30`},
		{"flex-shorthand", `<div style="display:flex;align-items:flex-start;width:300px"><div style="flex:none;width:50px;height:20px"></div><div id="target" style="flex:0 0 auto;width:30px;height:20px"></div></div>`, `r.x===50&&r.width===30`},
		{"logical-padding", `<div id="target" style="width:100px;height:20px;padding-inline:2px 3px;padding-block:4px 5px"></div>`, `r.width===105&&r.height===29`},
		{"size-constraints", `<div id="target" style="width:100px;max-width:3rem;height:20px;min-height:30px"></div>`, `r.width===48&&r.height===30`},
		{"auto-margins", `<div id="target" style="width:100px;height:20px;margin-inline:auto"></div>`, `r.x===590&&r.width===100&&r.y===0`},
	} {
		t.Run(test.name, func(t *testing.T) {
			html := `<style>body{margin:0}</style>` + test.html
			got, err := ExtractByExec([]byte(`export const routes=[];const r=document.getElementById('target').getBoundingClientRect();if(!(`+test.assert+`))throw Error(JSON.stringify(r));fetch('/geometry');`), ExecOptions{DocumentHTML: []byte(html)})
			if err != nil || len(got.Requests) != 1 {
				t.Fatalf("requests=%+v err=%v", got.Requests, err)
			}
		})
	}
}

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

func TestIntersectionScrollContainerAndClipping(t *testing.T) {
	html := `<style>body{margin:0}</style><div id="container" style="height:100px;width:200px;overflow:auto"><div style="height:300px"></div><div id="target" style="height:20px;width:100px"></div></div>`
	js := `export const routes=[];const container=document.getElementById('container'),target=document.getElementById('target');let seenOutside=false;const observer=new IntersectionObserver(entries=>{for(const e of entries){if(!e.isIntersecting)seenOutside=true;else {if(!seenOutside||container.scrollTop!==220||container.clientHeight!==100||container.scrollHeight!==320)throw Error('scroll extent '+container.scrollTop);observer.disconnect();fetch('/scrolled');}}},{root:container});observer.observe(target);`
	got, err := ExtractByExec([]byte(js), ExecOptions{DocumentHTML: []byte(html)})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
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

func TestContainerQueriesUseActualContainerWidth(t *testing.T) {
	for _, test := range []struct{ container, query, want string }{
		{`container-type:inline-size;width:500px`, `(min-width:400px)`, `100`},
		{`container: card / inline-size;width:500px`, `card (width >= 400px)`, `100`},
		{`container-type:inline-size;width:300px`, `(min-width:400px)`, `200`},
		{`width:500px`, `(min-width:400px)`, `200`},
	} {
		html := `<style>body{margin:0}.target{width:200px;height:20px}@container ` + test.query + `{.target{width:100px}}</style><div style="` + test.container + `"><div id="target" class="target"></div></div>`
		got, err := ExtractByExec([]byte(`export const routes=[];const r=document.getElementById('target').getBoundingClientRect();if(r.width!==`+test.want+`)throw Error('container width '+r.width);fetch('/container');`), ExecOptions{DocumentHTML: []byte(html)})
		if err != nil || len(got.Requests) != 1 {
			t.Fatalf("requests=%+v err=%v", got.Requests, err)
		}
	}
}
