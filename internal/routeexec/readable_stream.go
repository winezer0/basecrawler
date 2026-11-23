package routeexec

// A bounded subset of WHATWG readable streams. Data comes only from the
// supplied source; unsupported BYOB/writable piping fails explicitly.
const readableStreamSrc = `
var __streamBytes=0, __streamChunks=0, __streamCount=0, __streamPendingReads=0, __streamPulls=0;
globalThis.ReadableStream = class ReadableStream {
  constructor(source,strategy) {
    source=source||{};strategy=strategy||{};
    if(++__streamCount>64)throw new RangeError("stream count execution limit");
    if(source.type!==undefined&&source.type!=="bytes")throw new TypeError("unsupported stream source type");
    if(source.autoAllocateChunkSize!==undefined||strategy.size!==undefined)throw new TypeError("unsupported stream allocation/size strategy");
    this.__bytes=source.type==="bytes";
    this.__hwm=strategy.highWaterMark===undefined?(this.__bytes?0:1):Number(strategy.highWaterMark);
    if(!Number.isFinite(this.__hwm)||this.__hwm<0)throw new RangeError("invalid stream highWaterMark");
    this.__source=source;this.__state="readable";this.__queue=[];this.__queueSize=0;this.__reads=[];
    this.__reader=null;this.__closing=false;this.__started=false;this.__pulling=false;this.__pullAgain=false;
    const stream=this;
    this.__controller={
      enqueue:function(chunk){stream.__enqueue(chunk);},
      close:function(){if(stream.__state!=="readable"||stream.__closing)throw new TypeError("stream is not open");stream.__closing=true;if(!stream.__queue.length)stream.__close();},
      error:function(reason){stream.__error(reason);},
      get desiredSize(){return stream.__state==="errored"?null:stream.__state==="closed"?0:stream.__hwm-stream.__queueSize;},
      get byobRequest(){return null;}
    };
    const result=source.start===undefined?undefined:source.start.call(source,this.__controller);
    Promise.resolve(result).then(()=>{this.__started=true;this.__pull();},error=>this.__error(error));
  }
  get locked(){return this.__reader!==null;}
  __close(){
    this.__state="closed";
    while(this.__reads.length){__streamPendingReads--;this.__reads.shift().resolve({value:undefined,done:true});}
    if(this.__reader)this.__reader.__resolveClosed();
  }
  __error(reason){
    if(this.__state!=="readable")return;
    this.__state="errored";this.__reason=reason;this.__queue=[];this.__queueSize=0;
    while(this.__reads.length){__streamPendingReads--;this.__reads.shift().reject(reason);}
    if(this.__reader)this.__reader.__rejectClosed(reason);
  }
  __enqueue(chunk){
    if(this.__state!=="readable"||this.__closing)throw new TypeError("stream is not open");
    if(this.__bytes && (!(chunk instanceof Uint8Array)||!chunk.byteLength))throw new TypeError("byte stream requires nonempty Uint8Array");
    const bytes=typeof chunk==="string"?chunk.length*2:ArrayBuffer.isView(chunk)?chunk.byteLength:chunk instanceof ArrayBuffer?chunk.byteLength:1;
    if(++__streamChunks>4096 || (__streamBytes+=bytes)>4*1024*1024){const error=new RangeError("stream data execution limit");this.__error(error);throw error;}
    if(this.__reads.length){__streamPendingReads--;this.__reads.shift().resolve({value:chunk,done:false});}
    else {
      if(this.__queue.length>=1024){const error=new RangeError("stream queue execution limit");this.__error(error);throw error;}
      const size=this.__bytes?bytes:1;this.__queue.push({value:chunk,size:size});this.__queueSize+=size;
    }
    this.__pull();
  }
  __pull(){
    if(!this.__started||this.__state!=="readable"||this.__closing||typeof this.__source.pull!=="function")return;
    if(!this.__reads.length&&this.__controller.desiredSize<=0)return;
    if(this.__pulling){this.__pullAgain=true;return;}
    if(++__streamPulls>4096){this.__error(new RangeError("stream pull execution limit"));return;}
    this.__pulling=true;this.__pullAgain=false;
    Promise.resolve().then(()=>this.__state==="readable"&&!this.__closing?this.__source.pull.call(this.__source,this.__controller):undefined).then(()=>{
      this.__pulling=false;if(this.__pullAgain){this.__pullAgain=false;this.__pull();}
    },error=>{this.__pulling=false;this.__error(error);});
  }
  __read(){
    if(this.__state==="errored")return Promise.reject(this.__reason);
    if(this.__queue.length){
      const item=this.__queue.shift();this.__queueSize-=item.size;
      if(this.__closing&&!this.__queue.length)this.__close();else this.__pull();
      return Promise.resolve({value:item.value,done:false});
    }
    if(this.__state==="closed")return Promise.resolve({value:undefined,done:true});
    if(__streamPendingReads>=256)return Promise.reject(new RangeError("stream read execution limit"));
    return new Promise((resolve,reject)=>{this.__reads.push({resolve:resolve,reject:reject});__streamPendingReads++;this.__pull();});
  }
  getReader(options){
    if(options&&options.mode!==undefined)throw new TypeError("BYOB reader is unsupported");
    return new ReadableStreamDefaultReader(this);
  }
  cancel(reason){if(this.locked)return Promise.reject(new TypeError("stream is locked"));return this.__cancel(reason);}
  __cancel(reason){
    if(this.__state==="errored")return Promise.reject(this.__reason);
    if(this.__state==="closed")return Promise.resolve();
    this.__queue=[];this.__queueSize=0;this.__close();
    return Promise.resolve().then(()=>this.__source.cancel===undefined?undefined:this.__source.cancel.call(this.__source,reason)).then(()=>undefined);
  }
  tee(){
    const reader=this.getReader(), controllers=[], canceled=[false,false],reasons=[];
    let reading=null,finished=false,cancelResolve;
    const cancellation=new Promise(resolve=>{cancelResolve=resolve;});
    function pull(){
      if(finished)return Promise.resolve();if(reading)return reading;
      reading=reader.read().then(result=>{
        reading=null;
        if(result.done){finished=true;controllers.forEach((c,i)=>{if(!canceled[i])c.close();});cancelResolve();reader.releaseLock();return;}
        controllers.forEach((c,i)=>{if(!canceled[i])c.enqueue(result.value);});
      },error=>{finished=true;controllers.forEach((c,i)=>{if(!canceled[i])c.error(error);});cancelResolve();reader.releaseLock();});
      return reading;
    }
    return [0,1].map(i=>new ReadableStream({start(c){controllers[i]=c;},pull:pull,cancel(reason){
      canceled[i]=true;reasons[i]=reason;
      if(canceled[0]&&canceled[1]){finished=true;reader.cancel(reasons).then(cancelResolve,cancelResolve);}
      return cancellation;
    }}));
  }
  values(options){
    const reader=this.getReader();let finished=false;
    return {next:()=>finished?Promise.resolve({value:undefined,done:true}):reader.read().then(result=>{if(result.done){finished=true;reader.releaseLock();}return result;},error=>{finished=true;reader.releaseLock();throw error;}),return:()=>{
      if(finished)return Promise.resolve({done:true});finished=true;
      const done=options&&options.preventCancel?Promise.resolve():reader.cancel();
      return done.then(()=>{reader.releaseLock();return {done:true};},error=>{reader.releaseLock();throw error;});
    },[Symbol.asyncIterator](){return this;}};
  }
  [Symbol.asyncIterator](){return this.values();}
  pipeTo(){return Promise.reject(new TypeError("writable piping is unsupported"));}
  pipeThrough(){throw new TypeError("transform piping is unsupported");}
};
globalThis.ReadableStreamDefaultReader = class ReadableStreamDefaultReader {
  constructor(stream){
    if(!(stream instanceof ReadableStream)||stream.locked)throw new TypeError("stream is locked or invalid");
    this.__stream=stream;stream.__reader=this;
    this.closed=new Promise((resolve,reject)=>{this.__resolveClosed=resolve;this.__rejectClosed=reject;});
    this.closed.catch(()=>{});
    if(stream.__state==="closed")this.__resolveClosed();
    if(stream.__state==="errored")this.__rejectClosed(stream.__reason);
  }
  read(){return this.__stream?this.__stream.__read():Promise.reject(new TypeError("reader is released"));}
  cancel(reason){return this.__stream?this.__stream.__cancel(reason):Promise.reject(new TypeError("reader is released"));}
  releaseLock(){
    const stream=this.__stream;if(!stream)return;
    const error=new TypeError("reader is released");
    while(stream.__reads.length){__streamPendingReads--;stream.__reads.shift().reject(error);}
    this.__rejectClosed(error);stream.__reader=null;this.__stream=null;
  }
};
globalThis.window.ReadableStream=globalThis.self.ReadableStream=globalThis.ReadableStream;
globalThis.window.ReadableStreamDefaultReader=globalThis.self.ReadableStreamDefaultReader=globalThis.ReadableStreamDefaultReader;
`
