package routeexec

import (
	"errors"
	"testing"
)

func TestIntersectionObservedBoxes(t *testing.T) {
	for _, test := range []struct{ name, style, options, assertion string }{
		{"visible", "position:fixed;left:0px;top:0px;width:100px;height:100px", "{}", "e.isIntersecting && e.intersectionRatio===1"},
		{"half", "position:fixed;left:-50px;top:0px;width:100px;height:100px", "{threshold:[0,.5,1]}", "e.isIntersecting && e.intersectionRatio===.5"},
		{"outside", "position:fixed;left:0px;top:800px;width:100px;height:100px", "{}", "!e.isIntersecting && e.intersectionRatio===0"},
		{"margin", "position:fixed;left:0px;top:800px;width:100px;height:100px", "{rootMargin:'200px'}", "e.isIntersecting && e.intersectionRatio===1"},
		{"visibility", "position:fixed;left:0px;top:0px;width:100px;height:100px;visibility:hidden", "{}", "e.isIntersecting"},
		{"displaynone", "display:none", "{}", "!e.isIntersecting"},
	} {
		t.Run(test.name, func(t *testing.T) {
			html := []byte(`<div id="target" style="` + test.style + `"></div>`)
			js := []byte(`export const routes=[];let sync=true;const node=document.getElementById('target');const observer=new IntersectionObserver(entries=>{if(sync||entries.length!==1)throw Error('delivery');const e=entries[0];if(!(` + test.assertion + `))throw Error('geometry '+JSON.stringify(e.boundingClientRect));observer.disconnect();fetch('/observed');},` + test.options + `);observer.observe(node);observer.observe(node);sync=false;`)
			got, err := ExtractByExec(js, ExecOptions{DocumentHTML: html})
			if err != nil || len(got.Requests) != 1 {
				t.Fatalf("requests=%+v err=%v", got.Requests, err)
			}
		})
	}
}

func TestIntersectionUnknownDoesNotInventRequests(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];new IntersectionObserver(entries=>{if(entries.some(e=>e.isIntersecting))fetch('/wrong');}).observe(document.getElementById('target'));`), ExecOptions{DocumentHTML: []byte(`<a id="target" href="/actual">Text requires font layout</a>`)})
	if !errors.Is(err, ErrExecutionPending) || len(got.Requests) != 0 {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestIntersectionDisconnectBeforeDelivery(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];const observer=new IntersectionObserver(()=>{throw Error('disconnected callback');});observer.observe(document.getElementById('target'));observer.disconnect();fetch('/done');`), ExecOptions{DocumentHTML: []byte(`<div id="target"></div>`)})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestIntersectionScrollAndMutation(t *testing.T) {
	for _, js := range []string{
		`const observer=new IntersectionObserver(entries=>{for(const e of entries)if(e.isIntersecting){observer.disconnect();fetch('/scroll-'+scrollY);}});observer.observe(document.getElementById('target'));`,
		`const node=document.getElementById('target');const observer=new IntersectionObserver(entries=>{if(entries[0].isIntersecting){observer.disconnect();fetch('/changed');}else node.style.top='0px';});observer.observe(node);`,
	} {
		got, err := ExtractByExec([]byte(`export const routes=[];`+js), ExecOptions{DocumentHTML: []byte(`<div id="target" style="position:absolute;left:0px;top:1400px;width:100px;height:100px"></div>`)})
		if err != nil || len(got.Requests) != 1 {
			t.Fatalf("requests=%+v err=%v", got.Requests, err)
		}
	}
}

func TestMutationObserverActualRecords(t *testing.T) {
	js := `export const routes=[];let sync=true;const node=document.getElementById('target');const observer=new MutationObserver(records=>{if(sync||records.length!==4)throw Error('mutation delivery '+records.length);if(records[0].type!=='attributes'||records[0].oldValue!=='old'||records[1].addedNodes.length!==1||records[2].oldValue!=='before'||records[3].removedNodes.length!==1)throw Error('mutation record');observer.disconnect();fetch('/mutations');});observer.observe(node,{subtree:true,attributes:true,attributeFilter:['href'],attributeOldValue:true,childList:true,characterData:true,characterDataOldValue:true});node.setAttribute('class','ignored');node.setAttribute('href','new');const text=document.createTextNode('before');node.appendChild(text);text.data='after';node.textContent='replacement';sync=false;`
	got, err := ExtractByExec([]byte(js), ExecOptions{DocumentHTML: []byte(`<div id="target" href="old"></div>`)})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestIntersectionPercentageMarginAndThresholdCrossing(t *testing.T) {
	html := []byte(`<div id="target" style="position:fixed;left:0px;top:740px;width:100px;height:100px"></div>`)
	js := []byte(`export const routes=[];const node=document.getElementById('target');let calls=0;const observer=new IntersectionObserver(entries=>{calls++;const e=entries[0];if(calls===1){if(!e.isIntersecting||e.intersectionRatio!==1||e.rootBounds.top!==-128)throw Error('percentage margin');node.style.top='-178px';}else{if(e.intersectionRatio!==.5)throw Error('threshold crossing '+e.intersectionRatio);observer.disconnect();fetch('/threshold');}},{rootMargin:'10%',threshold:[0,.75,1]});observer.observe(node);`)
	got, err := ExtractByExec(js, ExecOptions{DocumentHTML: html})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestIntersectionFiniteScrollIsExplicitlyIncomplete(t *testing.T) {
	js := []byte(`export const routes=[];const node=document.getElementById('target');const observer=new IntersectionObserver(entries=>{for(const entry of entries)if(entry.isIntersecting){fetch('/step-'+scrollY);node.style.top=(parseFloat(node.style.top)+1000)+'px';}});observer.observe(node);`)
	got, err := ExtractByExec(js, ExecOptions{DocumentHTML: []byte(`<div id="target" style="position:absolute;top:1000px;left:0px;width:10px;height:10px"></div>`)})
	if !errors.Is(err, ErrExecutionPending) || len(got.Requests) != 32 {
		t.Fatalf("requests=%d err=%v", len(got.Requests), err)
	}
}
