package routeexec

import (
	"errors"
	"fmt"
	"testing"
)

func TestInlineSizeContainerDoesNotReadChildIntrinsicWidth(t *testing.T) {
	for _, width := range []int{300, 520} {
		for _, kind := range []string{"normal", "inline-size", "size"} {
			t.Run(fmt.Sprintf("%d/%s", width, kind), func(t *testing.T) {
				html := fmt.Sprintf(`<style>body{margin:0}@container (min-width:200px){#probe{animation-name:matched}}</style><header style="display:flex;width:%dpx;height:40px"><div id="target" style="container-type:%s;width:100%%;height:20px;padding-left:10px;padding-right:10px;min-width:auto;max-width:400px">Unknown font content<span id="probe"></span></div></header>`, width, kind)
				want := width
				if want > 420 {
					want = 420
				}
				js := fmt.Sprintf(`export const routes=[];const target=document.getElementById("target"),rect=target.getBoundingClientRect();if(rect.width!==%d||rect.height!==20)throw Error("dimensions "+rect.width+"/"+rect.height);if(getComputedStyle(document.getElementById("probe")).animationName!=="matched")throw Error("container query");fetch("/computed");`, want)
				got, err := ExtractByExec([]byte(js), ExecOptions{DocumentHTML: []byte(html)})
				if kind == "normal" {
					if !errors.Is(err, ErrExecutionPending) || len(got.Requests) != 0 {
						t.Fatalf("ordinary content lost dependency: %v %v", err, got.Requests)
					}
					return
				}
				if err != nil || len(got.Requests) != 1 {
					t.Fatalf("err=%v requests=%v", err, got.Requests)
				}
			})
		}
	}
}

func TestInlineSizeContainmentPreservesUnknownDependencies(t *testing.T) {
	for _, style := range []string{
		"height:auto",
		"height:20px;contain-intrinsic-width:120px",
		"height:20px;contain-intrinsic-size:120px 30px",
	} {
		t.Run(style, func(t *testing.T) {
			html := `<style>body{margin:0}</style><header style="display:flex;width:300px"><div id="target" style="container-type:inline-size;width:100%;` + style + `">Unknown font content</div></header>`
			got, err := ExtractByExec([]byte(`export const routes=[];document.getElementById("target").getBoundingClientRect();fetch("/computed");`), ExecOptions{DocumentHTML: []byte(html)})
			if !errors.Is(err, ErrExecutionPending) || len(got.Requests) != 0 {
				t.Fatalf("unknown dependency must remain pending: err=%v requests=%v", err, got.Requests)
			}
		})
	}
}
