package routeexec

import (
	"errors"
	"testing"
)

func TestCyclicPercentageIntrinsicContribution(t *testing.T) {
	for _, test := range []struct{ name, first, assert string }{
		{"preferred", `<div style="width:50%;height:20px"><div style="width:80px"></div></div>`, `r.x===90&&r.width===190`},
		{"max", `<div style="max-width:10%;height:20px"><div style="width:80px"></div></div>`, `r.x===90&&r.width===190`},
		{"min", `<div style="min-width:90%;height:20px"><div style="width:80px"></div></div>`, `r.x===90&&r.width===190`},
		{"nested", `<div style="width:100%;height:20px"><div style="width:50%"><div style="width:80px"></div></div></div>`, `r.x===90&&r.width===190`},
		{"padding-margin", `<div style="width:100%;padding-inline:5%;margin-inline:5%;height:20px"><div style="width:80px"></div></div>`, `r.x===90&&r.width===190`},
		{"fixed-min", `<div style="width:100%;min-width:100px;height:20px"><div style="width:80px"></div></div>`, `r.x===110&&r.width===170`},
		{"fixed-max", `<div style="width:100%;max-width:60px;height:20px"><div style="width:80px"></div></div>`, `r.x===70&&r.width===210`},
	} {
		t.Run(test.name, func(t *testing.T) {
			html := `<style>body{margin:0}</style><div style="display:grid;width:280px;grid-template-columns:auto 1fr;column-gap:10px;grid-template-rows:20px">` + test.first + `<div id="target"></div></div>`
			got, err := ExtractByExec([]byte(`export const routes=[];const r=document.getElementById('target').getBoundingClientRect();if(!(`+test.assert+`))throw Error(JSON.stringify(r));fetch('/'+['percent','verified'].join('-'));`), ExecOptions{DocumentHTML: []byte(html)})
			if err != nil || len(got.Requests) != 1 {
				t.Fatalf("requests=%+v error=%v", got.Requests, err)
			}
		})
	}
}

func TestPercentageReplacedContributionRemainsPending(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];document.getElementById('target').getBoundingClientRect();fetch('/incorrect');`), ExecOptions{DocumentHTML: []byte(`<div style="display:grid;grid-template-columns:auto 1fr"><img style="width:100%"><div id="target"></div></div>`)})
	if !errors.Is(err, ErrExecutionPending) || len(got.Requests) != 0 {
		t.Fatalf("requests=%+v error=%v", got.Requests, err)
	}
}
