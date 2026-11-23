package routeexec

import (
	"errors"
	"testing"
)

func TestFlexAllocationAndAlignment(t *testing.T) {
	for _, test := range []struct{ name, parent, children, assert string }{
		{"grow", "width:300px", `<div style="flex:1 1 0px;min-width:0;height:20px"></div><div id="target" style="flex:2 1 0px;min-width:0;height:20px"></div>`, `r.x===100&&r.width===200`},
		{"shrink", "width:300px", `<div style="width:200px;min-width:0;height:20px"></div><div id="target" style="width:200px;min-width:0;height:20px"></div>`, `r.x===150&&r.width===150`},
		{"scaled-shrink", "width:300px", `<div style="width:100px;min-width:0;height:20px"></div><div id="target" style="width:300px;min-width:0;height:20px"></div>`, `r.x===75&&r.width===225`},
		{"max-freeze", "width:300px", `<div style="flex:1 1 0px;min-width:0;max-width:50px;height:20px"></div><div id="target" style="flex:1 1 0px;min-width:0;height:20px"></div>`, `r.x===50&&r.width===250`},
		{"min-freeze", "width:300px", `<div style="width:200px;min-width:180px;height:20px"></div><div id="target" style="width:200px;min-width:0;height:20px"></div>`, `r.x===180&&r.width===120`},
		{"automatic-minimum", "width:200px", `<div style="width:200px;height:20px"><div style="width:180px"></div></div><div id="target" style="width:200px;min-width:0;height:20px"></div>`, `r.x===180&&r.width===20`},
		{"scrollable-minimum", "width:200px", `<div style="width:200px;height:20px;overflow:hidden"><div style="width:180px"></div></div><div id="target" style="width:200px;min-width:0;height:20px"></div>`, `r.x===100&&r.width===100`},
		{"fraction-grow", "width:300px", `<div style="flex:0.25 0 0px;min-width:0;height:20px"></div><div id="target" style="flex:0.25 0 0px;min-width:0;height:20px"></div>`, `r.x===75&&r.width===75`},
		{"space-between", "width:300px;justify-content:space-between", `<div style="width:50px;height:20px"></div><div id="target" style="width:50px;height:20px"></div>`, `r.x===250&&r.width===50`},
		{"center", "width:300px;justify-content:center", `<div style="width:50px;height:20px"></div><div id="target" style="width:50px;height:20px"></div>`, `r.x===150`},
		{"cross-center", "width:300px;height:100px;align-items:center", `<div id="target" style="width:50px;height:20px"></div>`, `r.y===40&&r.height===20`},
		{"cross-stretch", "width:300px;height:100px", `<div id="target" style="width:50px"></div>`, `r.y===0&&r.height===100`},
		{"auto-main-margin", "width:300px", `<div style="width:50px;height:20px"></div><div id="target" style="width:50px;height:20px;margin-left:auto"></div>`, `r.x===250`},
		{"auto-cross-margin", "width:300px;height:100px", `<div id="target" style="width:50px;height:20px;margin-top:auto"></div>`, `r.y===80`},
		{"self-alignment", "width:300px;height:100px;align-items:flex-start", `<div id="target" style="width:50px;height:20px;align-self:flex-end"></div>`, `r.y===80`},
		{"order", "width:300px", `<div id="target" style="order:1;width:50px;height:20px"></div><div style="width:100px;height:20px"></div>`, `r.x===100`},
		{"column-grow", "width:100px;height:300px;flex-direction:column", `<div style="flex:1 1 0px;min-height:0"></div><div id="target" style="flex:2 1 0px;min-height:0"></div>`, `r.y===100&&r.height===200&&r.width===100`},
		{"column-auto", "width:100px;flex-direction:column;gap:10px", `<div style="height:20px"></div><div id="target" style="height:40px"></div>`, `r.y===30&&r.height===40&&r.width===100`},
		{"column-between", "width:100px;height:300px;flex-direction:column;justify-content:space-between", `<div style="height:20px"></div><div id="target" style="height:40px"></div>`, `r.y===260&&r.height===40`},
		{"padding-gap", "width:300px;padding:10px;gap:10px", `<div style="width:200px;min-width:0;height:20px"></div><div id="target" style="width:200px;min-width:0;height:20px"></div>`, `r.x===165&&r.y===10&&r.width===145`},
		{"percentage-basis", "width:300px;gap:10px", `<div style="flex:0 0 25%;height:20px"></div><div id="target" style="flex:0 0 25%;height:20px"></div>`, `r.x===85&&r.width===75`},
		{"nested", "width:300px;align-items:center", `<div style="width:100px;height:100px"></div><div style="display:flex;flex-direction:column;width:200px"><div style="height:20px"></div><div id="target" style="height:40px"></div></div>`, `r.x===100&&r.y===40&&r.height===40&&r.width===200`},
		{"nested-stretch", "width:300px;height:200px", `<div style="display:flex;flex-direction:column;width:200px"><div style="flex:1 1 0px;min-height:0"></div><div id="target" style="flex:1 1 0px;min-height:0"></div></div>`, `r.y===100&&r.height===100&&r.width===200`},
	} {
		t.Run(test.name, func(t *testing.T) {
			html := `<style>body{margin:0}</style><div style="display:flex;` + test.parent + `">` + test.children + `</div>`
			got, err := ExtractByExec([]byte(`export const routes=[];const r=document.getElementById('target').getBoundingClientRect();if(!(`+test.assert+`))throw Error(JSON.stringify(r));fetch('/'+['flex','verified'].join('-'));`), ExecOptions{DocumentHTML: []byte(html)})
			if err != nil || len(got.Requests) != 1 {
				t.Fatalf("requests=%+v error=%v", got.Requests, err)
			}
		})
	}
}

func TestUnsupportedFlexDoesNotSendRequests(t *testing.T) {
	for _, style := range []string{"flex-wrap:wrap", "flex-direction:row-reverse", "align-items:baseline"} {
		t.Run(style, func(t *testing.T) {
			got, err := ExtractByExec([]byte(`export const routes=[];document.getElementById('target').getBoundingClientRect();fetch('/incorrect');`), ExecOptions{DocumentHTML: []byte(`<div style="display:flex;` + style + `"><div id="target" style="width:100px;height:20px"></div></div>`)})
			if !errors.Is(err, ErrExecutionPending) || len(got.Requests) != 0 {
				t.Fatalf("requests=%+v error=%v", got.Requests, err)
			}
		})
	}
}

func TestFlexCacheInvalidatesAfterStyleMutation(t *testing.T) {
	html := `<style>body{margin:0}</style><div id="parent" style="display:flex;width:300px"><div style="flex:1 1 0px;min-width:0;height:20px"></div><div id="target" style="flex:1 1 0px;min-width:0;height:20px"></div></div>`
	got, err := ExtractByExec([]byte(`export const routes=[];const node=document.getElementById('target');if(node.getBoundingClientRect().width!==150)throw Error('initial');document.getElementById('parent').style.width='400px';const r=node.getBoundingClientRect();if(r.width!==200||r.x!==200)throw Error('stale layout');fetch('/'+['updated','layout'].join('-'));`), ExecOptions{DocumentHTML: []byte(html)})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("requests=%+v error=%v", got.Requests, err)
	}
}
