package routeexec

import (
	"errors"
	"testing"
)

func TestResizeObserverMeasuredDeliveryAndMutation(t *testing.T) {
	for _, box := range []string{"content-box", "border-box", "device-pixel-content-box"} {
		t.Run(box, func(t *testing.T) {
			js := `export const routes=[];const node=document.getElementById('target');let sync=true,n=0;const observer=new ResizeObserver((entries,self)=>{if(sync||entries.length!==1||self!==observer)throw Error('delivery');const e=entries[0];if(e.target!==node||e.contentRect.x!==4||e.contentRect.y!==4||e.contentRect.height!==30||e.borderBoxSize[0].blockSize!==42||e.devicePixelContentBoxSize[0].blockSize!==30)throw Error('boxes '+JSON.stringify(e));n++;if(n===1){if(e.contentRect.width!==80||e.borderBoxSize[0].inlineSize!==92)throw Error('initial width');node.style.width='100px';}else {if(n!==2||e.contentRect.width!==100)throw Error('changed width');observer.disconnect();fetch('/measured-'+e.contentRect.width);}},null);observer.observe(node,{box:'` + box + `'});sync=false;`
			got, err := ExtractByExec([]byte(js), ExecOptions{DocumentHTML: []byte(`<div id="target" style="position:fixed;left:0px;top:0px;width:80px;height:30px;padding:4px;border:2px solid"></div>`)})
			if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/measured-100" {
				t.Fatalf("result=%+v err=%v", got, err)
			}
		})
	}
}

func TestResizeObserverUnknownTargetDoesNotBlockKnownTarget(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];const observer=new ResizeObserver(entries=>{if(entries.length!==1||entries[0].target.id!=='known')throw Error('invented geometry');fetch('/known');});observer.observe(document.getElementById('unknown'));observer.observe(document.getElementById('known'));`), ExecOptions{DocumentHTML: []byte(`<div id="unknown">Unknown font metrics</div><div id="known" style="position:fixed;left:0px;top:0px;width:80px;height:30px"></div>`)})
	if !errors.Is(err, ErrExecutionPending) || len(got.Requests) != 1 || got.Requests[0].Raw != "/known" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestResizeObserverCancellationAndValidation(t *testing.T) {
	js := `export const routes=[];const node=document.getElementById('target');let count=0;for(const operation of [()=>new ResizeObserver(null),()=>new ResizeObserver(()=>{}).observe({}),()=>new ResizeObserver(()=>{}).observe(node,{box:'invalid'}),()=>new ResizeObserver(()=>{}).unobserve({})]){try{operation()}catch(e){if(e instanceof TypeError)count++;}}if(count!==4)throw Error('validation');const observer=new ResizeObserver(()=>{throw Error('cancelled delivery');});observer.observe(node);observer.unobserve(node);observer.observe(node);observer.disconnect();fetch('/cancelled');`
	got, err := ExtractByExec([]byte(js), ExecOptions{DocumentHTML: []byte(`<div id="target" style="width:80px;height:30px"></div>`)})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}

func TestResizeObserverNoSizeChangeAndHiddenTransition(t *testing.T) {
	js := `export const routes=[];const node=document.getElementById('target');let count=0;const observer=new ResizeObserver(entries=>{count++;if(count===1){node.style.left='20px';setTimeout(()=>{if(count!==1)throw Error('position triggered resize');node.style.display='none';},1);}else{if(count!==2||entries[0].borderBoxSize[0].inlineSize!==0)throw Error('hidden');observer.disconnect();fetch('/hidden');}});observer.observe(node);`
	got, err := ExtractByExec([]byte(js), ExecOptions{DocumentHTML: []byte(`<div id="target" style="position:fixed;left:0px;top:0px;width:80px;height:30px"></div>`)})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("result=%+v err=%v", got, err)
	}
}
