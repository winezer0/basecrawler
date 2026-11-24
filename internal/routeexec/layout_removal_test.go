package routeexec

import (
	"errors"
	"testing"
)

func TestRemovedResizeObserverAllowsFeatureFallback(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];if(typeof ResizeObserver!=="undefined"||typeof window.ResizeObserver!=="undefined")throw Error("removed observer exposed");fetch('/fallback');`), ExecOptions{DocumentHTML: []byte(`<div></div>`)})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/fallback" {
		t.Fatalf("requests=%v err=%v", got.Requests, err)
	}
}

func TestFontFaceDoesNotDownloadOrMeasure(t *testing.T) {
	var dependencies []string
	got, err := ExtractByExec([]byte(`export const routes=[];const node=document.getElementById('target');if(getComputedStyle(node).getPropertyValue('color')!=='red')throw Error('style lost');fetch('/independent');node.getBoundingClientRect();fetch('/invented');`), ExecOptions{
		DocumentHTML: []byte(`<style>@font-face{font-family:Removed;src:url('/font.ttf')}#target{font-family:Removed;color:red;width:100px;height:20px}</style><div id="target">Text</div>`),
		OnDependency: func(value string) { dependencies = append(dependencies, value) },
	})
	if !errors.Is(err, ErrExecutionPending) || len(dependencies) != 0 || len(got.Requests) != 1 || got.Requests[0].Raw != "/independent" {
		t.Fatalf("requests=%v dependencies=%v err=%v", got.Requests, dependencies, err)
	}
}

func TestPositionedPixelBoxRetainsMinMaxAndPadding(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];const box=document.getElementById('target').getBoundingClientRect();if(box.width!==64||box.height!==34||box.x!==10||box.y!==20)throw Error(JSON.stringify(box));fetch('/positioned');`), ExecOptions{DocumentHTML: []byte(`<div id="target" style="position:fixed;left:10px;top:20px;width:100px;max-width:50px;height:10px;min-height:20px;padding:5px;border:2px solid black"></div>`)})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/positioned" {
		t.Fatalf("requests=%v err=%v", got.Requests, err)
	}
}

func TestElementScrollExtentDoesNotInventLayout(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];const height=document.getElementById('target').scrollHeight;fetch('/height/'+height);`), ExecOptions{DocumentHTML: []byte(`<div id="target" style="position:fixed;top:0px;left:0px;width:20px;height:20px;overflow:auto"><div style="height:200px"></div></div>`)})
	if !errors.Is(err, ErrExecutionPending) || len(got.Requests) != 0 {
		t.Fatalf("requests=%v err=%v", got.Requests, err)
	}
}
