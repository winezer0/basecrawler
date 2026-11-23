package routeexec

import (
	"testing"

	"github.com/dop251/goja"
)

func runStreamCheck(t *testing.T, source string) {
	t.Helper()
	vm := newExecutionRuntime()
	if _, err := vm.RunString(execPrelude); err != nil {
		t.Fatal(err)
	}
	v, err := vm.RunString("(async function(){" + source + "\nreturn 'ok';})()")
	if err != nil {
		t.Fatal(err)
	}
	promise, ok := v.Export().(*goja.Promise)
	if !ok || promise.State() != goja.PromiseStateFulfilled {
		if ok {
			t.Fatalf("promise state=%v result=%v", promise.State(), promise.Result())
		}
		t.Fatalf("not a Promise: %v", v)
	}
	if promise.Result().String() != "ok" {
		t.Fatalf("result=%v", promise.Result())
	}
	if pending := vm.Get("__streamPendingReads").ToInteger(); pending != 0 {
		t.Fatalf("leaked reads=%d", pending)
	}
}

func TestReadableStreamPreservesQueuedDataAndClose(t *testing.T) {
	runStreamCheck(t, `
const stream=new ReadableStream({start(c){c.enqueue(new Uint8Array([65,66]));c.enqueue(new Uint8Array([67]));c.close();}});
const reader=stream.getReader();if(!stream.locked)throw Error("reader did not lock");
let closed=false;reader.closed.then(()=>closed=true);
const first=await reader.read();if(first.done||first.value[1]!==66||closed)throw Error("bad first chunk");
const second=await reader.read();if(second.done||second.value[0]!==67)throw Error("bad second chunk");
const end=await reader.read();await reader.closed;if(!end.done||!closed)throw Error("not closed");
reader.releaseLock();if(stream.locked)throw Error("lock leaked");
`)
}

func TestReadableStreamAsyncStartPullAndCancel(t *testing.T) {
	runStreamCheck(t, `
let pulls=0,canceled;
const stream=new ReadableStream({async start(c){await Promise.resolve();c.enqueue("start");},pull(c){pulls++;c.enqueue("pull-"+pulls);},cancel(reason){canceled=reason;}},{highWaterMark:0});
const reader=stream.getReader();
if((await reader.read()).value!=="start"||(await reader.read()).value!=="pull-1"||pulls!==1)throw Error("bad pull ordering");
await reader.cancel("stop");if(canceled!=="stop"||!(await reader.read()).done)throw Error("bad cancellation");reader.releaseLock();
`)
}

func TestReadableStreamPropagatesErrorsAndReleasedReads(t *testing.T) {
	runStreamCheck(t, `
let controller;const stream=new ReadableStream({start(c){controller=c;}});
const reader=stream.getReader();const pending=reader.read().then(()=>{throw Error("expected rejection");},e=>e.message);
controller.error(new Error("source-failed"));if(await pending!=="source-failed")throw Error("error lost");
await reader.closed.catch(e=>{if(e.message!=="source-failed")throw e;});reader.releaseLock();
const second=new ReadableStream();const r=second.getReader();const read=r.read().catch(e=>e instanceof TypeError);r.releaseLock();if(!await read)throw Error("read not released");
`)
}

func TestReadableStreamTeeAndAsyncIteration(t *testing.T) {
	runStreamCheck(t, `
const input=new ReadableStream({start(c){c.enqueue("a");c.enqueue("b");c.close();}});
const branches=input.tee();
const readers=branches.map(s=>s.getReader());
for(const reader of readers){if((await reader.read()).value!=="a"||(await reader.read()).value!=="b"||!(await reader.read()).done)throw Error("tee data lost");reader.releaseLock();}
const stream=new ReadableStream({start(c){c.enqueue("actual");c.close();}});
const iterator=stream.values();if((await iterator.next()).value!=="actual"||!(await iterator.next()).done||stream.locked)throw Error("iterator failed");
if(!(await iterator.next()).done)throw Error("finished iterator restarted");
`)
}

func TestReadableStreamBoundsAndUnsupportedModes(t *testing.T) {
	runStreamCheck(t, `
let limited=false;try{new ReadableStream({start(c){c.enqueue(new Uint8Array(4*1024*1024+1));}});}catch(e){limited=e instanceof RangeError;}if(!limited)throw Error("missing byte limit");
`)
	runStreamCheck(t, `
let unsupported=false;try{new ReadableStream().getReader({mode:"byob"});}catch(e){unsupported=e instanceof TypeError;}if(!unsupported)throw Error("BYOB pretended supported");
const stream=new ReadableStream({type:"bytes",start(c){c.enqueue(new Uint8Array([7]));c.close();}});const r=stream.getReader();if((await r.read()).value[0]!==7||!(await r.read()).done)throw Error("byte reader failed");r.releaseLock();
`)
}
