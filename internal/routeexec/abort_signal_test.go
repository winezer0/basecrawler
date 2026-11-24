package routeexec

import "testing"

func TestAbortStateEventsAndRequests(t *testing.T) {
	js := `export const routes=[];const controller=new AbortController();let calls=0;const reason={cancelled:true};controller.signal.addEventListener('abort',event=>{if(event.target!==controller.signal)throw Error('target');calls++;});controller.abort(reason);controller.abort('ignored');if(!controller.signal.aborted||controller.signal.reason!==reason||calls!==1)throw Error('abort state');try{controller.signal.throwIfAborted();throw Error('missing throw');}catch(error){if(error!==reason)throw error;}fetch('/pre-cancelled',{signal:controller.signal}).catch(error=>{if(error!==reason)throw Error('rejection');});const late=new AbortController();fetch('/cancelled-before-scheduling',{signal:late.signal});late.abort();fetch('/kept');`
	got, err := ExtractByExec([]byte(js), ExecOptions{})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/kept" {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestAbortCompositionTimeoutAndListenerCleanup(t *testing.T) {
	js := `export const routes=[];const controller=new AbortController(),target=new EventTarget();let calls=0;target.addEventListener('change',()=>calls++,{signal:controller.signal});target.dispatchEvent(new Event('change'));const combined=AbortSignal.any([controller.signal]);controller.abort('stop');target.dispatchEvent(new Event('change'));if(calls!==1||combined.reason!=='stop'||AbortSignal.abort().reason.name!=='AbortError')throw Error('composition');const signal=AbortSignal.timeout(5);signal.addEventListener('abort',()=>{if(signal.reason.name!=='TimeoutError')throw Error('timeout');fetch('/timeout');});const requestController=new AbortController();const request=new Request('/request-cancel',{signal:requestController.signal});fetch(request.clone());requestController.abort();`
	got, err := ExtractByExec([]byte(js), ExecOptions{})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/timeout" {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestObservedFetchCancellationPreventsScheduling(t *testing.T) {
	js := `export const routes=[];const controller=new AbortController();let count=0;const target=new EventTarget();target.addEventListener('change',()=>count++,false);target.dispatchEvent(new Event('change'));if(count!==1)throw Error('boolean event options');fetch('/cancelled',{signal:controller.signal}).catch(error=>{if(error!=='stop')throw Error('wrong cancellation');fetch('/kept');});controller.abort('stop');`
	got, err := ExtractByExec([]byte(js), ExecOptions{DocumentHTML: []byte(`<div></div>`)})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/kept" {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestDOMExceptionSupportsUnmountCancellation(t *testing.T) {
	source := []byte(`export const routes=[];const e=new DOMException('unmount','AbortError');if(!(e instanceof Error)||!(e instanceof DOMException)||e.name!=='AbortError'||e.message!=='unmount'||e.code!==20||new DOMException().name!=='Error')throw Error('exception');const controller=new AbortController();fetch('/cancelled',{signal:controller.signal}).catch(reason=>{if(reason!==e)throw Error('reason');fetch('/after-cleanup')});controller.abort(e);if(!(AbortSignal.abort().reason instanceof DOMException))throw Error('default abort reason');`)
	got, err := ExtractByExec(source, ExecOptions{DocumentHTML: []byte(`<main></main>`)})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/after-cleanup" {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}
