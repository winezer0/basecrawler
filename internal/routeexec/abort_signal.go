package routeexec

// Abort state and algorithms belong to a VM, never to a crawler-wide singleton.
const abortSignalSrc = `
class DOMException extends Error {
 constructor(message="",name="Error"){super(String(message));Object.defineProperty(this,"name",{value:String(name),configurable:true});}
 get code(){return ({IndexSizeError:1,HierarchyRequestError:3,WrongDocumentError:4,InvalidCharacterError:5,NoModificationAllowedError:7,NotFoundError:8,NotSupportedError:9,InUseAttributeError:10,InvalidStateError:11,SyntaxError:12,InvalidModificationError:13,NamespaceError:14,InvalidAccessError:15,TypeMismatchError:17,SecurityError:18,NetworkError:19,AbortError:20,URLMismatchError:21,QuotaExceededError:22,TimeoutError:23,InvalidNodeTypeError:24,DataCloneError:25})[this.name]||0;}
}
Object.defineProperty(DOMException.prototype,Symbol.toStringTag,{value:"DOMException",configurable:true});
globalThis.DOMException=window.DOMException=DOMException;
var __abortStates=new WeakMap(),__abortToken={};
function __abortError(name,message){return new DOMException(message,name);}
function __abortSignal(signal,reason){
 var state=__abortStates.get(signal);if(!state)throw new TypeError("invalid AbortSignal");if(state.aborted)return;
 state.aborted=true;state.reason=reason===undefined?__abortError("AbortError","The operation was aborted"):reason;
 for(const algorithm of Array.from(state.algorithms))algorithm();state.algorithms.clear();
 var event=new Event("abort");signal.dispatchEvent(event);if(typeof signal.onabort==="function"){event.currentTarget=signal;try{signal.onabort.call(signal,event);}catch(error){reportError(error);}finally{event.currentTarget=null;}}
}
function __onAbort(signal,algorithm){var state=__abortStates.get(signal);if(!state)throw new TypeError("invalid AbortSignal");if(state.aborted)algorithm();else state.algorithms.add(algorithm);return ()=>state.algorithms.delete(algorithm);}
class AbortSignal extends EventTarget {
 constructor(token){super();if(token!==__abortToken)throw new TypeError("Illegal constructor");__abortStates.set(this,{aborted:false,reason:undefined,algorithms:new Set()});this.onabort=null;}
 get aborted(){var state=__abortStates.get(this);if(!state)throw new TypeError("invalid AbortSignal");return state.aborted;}
 get reason(){var state=__abortStates.get(this);if(!state)throw new TypeError("invalid AbortSignal");return state.reason;}
 throwIfAborted(){if(this.aborted)throw this.reason;}
 static abort(reason){var signal=new AbortSignal(__abortToken);__abortSignal(signal,reason);return signal;}
 static timeout(milliseconds){milliseconds=Number(milliseconds);if(!Number.isSafeInteger(milliseconds)||milliseconds<0)throw new RangeError("invalid abort timeout");var signal=new AbortSignal(__abortToken);setTimeout(()=>__abortSignal(signal,__abortError("TimeoutError","The operation timed out")),milliseconds);return signal;}
 static any(signals){var result=new AbortSignal(__abortToken),sources=Array.from(signals);if(sources.length>4096)throw new RangeError("abort source limit");for(const source of sources)if(!__abortStates.has(source))throw new TypeError("invalid AbortSignal");for(const source of sources)if(source.aborted){__abortSignal(result,source.reason);return result;}var remove=[];for(const source of sources)remove.push(__onAbort(source,()=>__abortSignal(result,source.reason)));__onAbort(result,()=>{for(const fn of remove)fn();});return result;}
}
class AbortController {
 constructor(){Object.defineProperty(this,"signal",{value:new AbortSignal(__abortToken),enumerable:true});}
 abort(reason){__abortSignal(this.signal,reason);}
}
globalThis.AbortSignal=window.AbortSignal=AbortSignal;globalThis.AbortController=window.AbortController=AbortController;
`
