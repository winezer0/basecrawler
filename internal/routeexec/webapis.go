package routeexec

import (
	"encoding/base64"
	"github.com/dop251/goja"
)

func newExecutionRuntime() *goja.Runtime {
	vm := goja.New()
	installURLParser(vm)
	installPromiseDiagnostics(vm)
	console := vm.NewObject()
	noConsoleOutput := func(goja.FunctionCall) goja.Value { return goja.Undefined() }
	for _, name := range []string{
		"assert", "clear", "count", "countReset", "debug", "dir", "dirxml", "error",
		"group", "groupCollapsed", "groupEnd", "info", "log", "table", "time", "timeEnd",
		"timeLog", "trace", "warn",
	} {
		_ = console.Set(name, noConsoleOutput)
	}
	_ = vm.Set("console", console)
	installTextDecoder(vm)
	_ = vm.Set("__encodeBase64", func(call goja.FunctionCall) goja.Value {
		raw, ok := call.Argument(0).Export().([]uint8)
		if !ok || len(raw) > 4<<20 {
			panic(vm.NewTypeError("invalid base64 input"))
		}
		return vm.ToValue(base64.StdEncoding.EncodeToString(raw))
	})
	_ = vm.Set("__decodeBase64", func(call goja.FunctionCall) goja.Value {
		text := call.Argument(0).String()
		if len(text) > 4<<20 {
			panic(vm.NewTypeError("base64 input exceeds execution limit"))
		}
		raw, err := base64.StdEncoding.DecodeString(text)
		if err != nil {
			panic(vm.NewTypeError("invalid base64 input"))
		}
		return vm.ToValue(raw)
	})
	_ = vm.Set("__utf8Bytes", func(call goja.FunctionCall) goja.Value {
		s := call.Argument(0).String()
		if len(s) > 4<<20 {
			panic(vm.NewTypeError("TextEncoder input exceeds execution limit"))
		}
		return vm.ToValue([]byte(s))
	})
	return vm
}

// Bounded initialization APIs, not DOM rendering or a browser event loop.
// Timers remain disabled by the existing execution prelude.
const webAPIsSrc = `
globalThis.btoa=function(value){
  value=String(value);if(value.length>4194304)throw new RangeError("base64 input exceeds execution limit");
  var bytes=new Uint8Array(value.length);
  for(var i=0;i<value.length;i++){var code=value.charCodeAt(i);if(code>255)throw new TypeError("btoa requires a byte string");bytes[i]=code;}
  return __encodeBase64(bytes);
};
globalThis.atob=function(value){
  value=String(value).replace(/[\t\n\f\r ]/g,"");
  if(value.length%4===0)value=value.replace(/={1,2}$/,"");
  if(value.length%4===1||/[^A-Za-z0-9+/]/.test(value))throw new TypeError("invalid base64 input");
  while(value.length%4)value+="=";
  var bytes=__decodeBase64(value),out="";for(var i=0;i<bytes.length;i++)out+=String.fromCharCode(bytes[i]);return out;
};
// A bounded Performance subset used by application startup and router code.
// Values are VM-local; marks never pretend to measure browser/network activity.
var __performanceOrigin = Date.now(), __performanceLast = 0, __performanceEntries = [], __performanceMarks = Object.create(null);
globalThis.performance = {
  timeOrigin: __performanceOrigin,
  now: function () { var n=Date.now()-__performanceOrigin;if(n<__performanceLast)n=__performanceLast;return (__performanceLast=n); },
  mark: function (name, options) { name=String(name);var start=options&&typeof options.startTime==="number"?options.startTime:this.now();var e={name:name,entryType:"mark",startTime:start,duration:0};__performanceEntries.push(e);__performanceMarks[name]=start;return e; },
  measure: function (name, start, end) { name=String(name);var a=typeof start==="string"?__performanceMarks[start]:0;var b=typeof end==="string"?__performanceMarks[end]:this.now();if(a===undefined||b===undefined)throw new SyntaxError("performance mark not found");var e={name:name,entryType:"measure",startTime:a,duration:Math.max(0,b-a)};__performanceEntries.push(e);return e; },
  clearMarks: function (name) { if(name===undefined){__performanceMarks=Object.create(null);__performanceEntries=__performanceEntries.filter(function(e){return e.entryType!=="mark";});return;}name=String(name);delete __performanceMarks[name];__performanceEntries=__performanceEntries.filter(function(e){return e.entryType!=="mark"||e.name!==name;}); },
  clearMeasures: function (name) { __performanceEntries=__performanceEntries.filter(function(e){return e.entryType!=="measure"||(name!==undefined&&e.name!==String(name));}); },
  getEntries: function () { return __performanceEntries.slice(); },
  getEntriesByName: function (name, type) { return __performanceEntries.filter(function(e){return e.name===String(name)&&(type===undefined||e.entryType===String(type));}); },
  getEntriesByType: function (type) { return __performanceEntries.filter(function(e){return e.entryType===String(type);}); },
  toJSON: function () { return {timeOrigin:this.timeOrigin}; }
};
globalThis.window.performance = globalThis.self.performance = globalThis.performance;
globalThis.queueMicrotask = function (callback) {
  if (typeof callback !== "function") throw new TypeError("callback must be a function");
  Promise.resolve().then(callback);
};
globalThis.Event = class Event {
  constructor(type, options) { this.type=String(type);this.cancelable=!!(options&&options.cancelable);this.bubbles=!!(options&&options.bubbles);this.composed=!!(options&&options.composed);this.defaultPrevented=false; }
  preventDefault() { if(this.cancelable)this.defaultPrevented=true; }
  stopPropagation(){this.__stopped=true;}
  stopImmediatePropagation(){this.__stopped=true;this.__immediate=true;}
  composedPath(){return (this.__pathView||this.__path||[]).slice();}
};
globalThis.CustomEvent=class CustomEvent extends Event {constructor(type,options){super(type,options);this.detail=options&&options.detail!==undefined?options.detail:null;}};
window.CustomEvent=CustomEvent;
globalThis.EventTarget = class EventTarget {
  constructor() { this.__listeners=Object.create(null); }
  addEventListener(type,callback,options) {
    if(!callback)return;
    var signal=options&&typeof options==="object"?options.signal:undefined,capture=typeof options==="boolean"?options:!!(options&&options.capture);
    if(signal!=null&&!(signal instanceof AbortSignal))throw new TypeError("invalid listener signal");if(signal&&signal.aborted)return;
    var list=this.__listeners[String(type)]||(this.__listeners[String(type)]=[]);
    if(!list.some(x=>x.callback===callback&&x.capture===capture)){var listener={callback:callback,capture:capture,once:!!(options&&options.once)};list.push(listener);if(signal)listener.cleanup=__onAbort(signal,()=>this.removeEventListener(type,callback,capture));}
  }
  removeEventListener(type,callback,options) {var k=String(type),capture=typeof options==="boolean"?options:!!(options&&options.capture);this.__listeners[k]=(this.__listeners[k]||[]).filter(x=>{if(x.callback!==callback||x.capture!==capture)return true;if(x.cleanup)x.cleanup();return false;});}
  dispatchEvent(event) {
    if(!event||typeof event.type!=="string")throw new TypeError("invalid event");
    if(event.__dispatching)throw new TypeError("event is already dispatching");
    event.__dispatching=true;event.target=this;event.__stopped=false;event.__immediate=false;
    var original=this,originalRoot=typeof this.getRootNode==='function'?this.getRootNode():null;
    function eventParent(node){var slot=typeof __slotFor==='function'?__slotFor(node):null;if(slot)return slot;if(node.parentNode)return node.parentNode;return node.host&&(event.composed||node!==originalRoot)?node.host:null;}
    var path=[this],parent=eventParent(this);
    while(parent&&path.indexOf(parent)===-1){path.push(parent);parent=eventParent(parent);}
    if(path[path.length-1]&&path[path.length-1].nodeType===9&&path.indexOf(window)===-1)path.push(window);
    event.__path=path;
    function within(root,node){for(var current=node;current;current=current.parentNode||current.host)if(current===root)return true;return false;}
    function retarget(target){var node=original;while(node&&typeof node.getRootNode==='function'){var root=node.getRootNode();if(!root.host||within(root,target))break;node=root.host;}return node;}
    function visible(node,target){for(var current=node;current&&typeof current.getRootNode==='function';){var root=current.getRootNode();if(!root.host)break;if(root.mode==='closed'&&!within(root,target))return false;current=root.host;}return true;}
    function invoke(target,capture,phase){
      event.currentTarget=target;event.target=retarget(target);event.eventPhase=event.target===target?2:phase;
      event.__pathView=path.filter(node=>visible(node,target));
      var list=target.__listeners&&target.__listeners[event.type]||[];
      for(const x of list.slice()){
        if(event.__immediate)break;
        if(x.capture!==capture||!(target.__listeners[event.type]||[]).includes(x))continue;
        if(x.once)target.removeEventListener(event.type,x.callback,x.capture);
        try{if(typeof x.callback==="function")x.callback.call(target,event);
          else if(typeof x.callback.handleEvent==="function")x.callback.handleEvent(event);}
        catch(error){if(typeof reportError==="function")reportError(error);else throw error;}
      }
      if(!capture&&!event.__immediate&&typeof target["on"+event.type]==="function"){
        try{if(target["on"+event.type].call(target,event)===false)event.preventDefault();}
        catch(error){if(typeof reportError==="function")reportError(error);else throw error;}
      }
    }
    try{
      for(var i=path.length-1;i>0&&!event.__stopped;i--)invoke(path[i],true,1);
      if(!event.__stopped){invoke(this,true,2);if(!event.__immediate)invoke(this,false,2);}
      for(var i=1;i<path.length&&!event.__stopped;i++)if(event.bubbles||retarget(path[i])===path[i])invoke(path[i],false,3);
    } finally {event.target=retarget(path[path.length-1]);event.currentTarget=null;event.eventPhase=0;event.__dispatching=false;event.__path=[];event.__pathView=[];}
    return !event.defaultPrevented;
  }
};
globalThis.TextEncoder = class TextEncoder {
  get encoding() { return "utf-8"; }
  encode(input) { return new Uint8Array(__utf8Bytes(input===undefined?"":String(input))); }
};
// Window is an EventTarget with its own listeners, never a no-op event sink.
window.__listeners=Object.create(null);
for(const method of ["addEventListener","removeEventListener","dispatchEvent"]){window[method]=EventTarget.prototype[method];globalThis[method]=EventTarget.prototype[method].bind(window);}
window.Event=Event;window.EventTarget=EventTarget;
function __memoryStorage(){
 var values=new Map(),bytes=0;
 return {get length(){return values.size;},key:function(index){return Array.from(values.keys())[Number(index)]??null;},getItem:function(key){key=String(key);return values.has(key)?values.get(key):null;},setItem:function(key,value){key=String(key);value=String(value);var next=bytes+(values.has(key)?0:key.length)+value.length-(values.get(key)||"").length;if(next>1048576)throw new RangeError("storage quota exceeded");values.set(key,value);bytes=next;},removeItem:function(key){key=String(key);if(values.has(key)){bytes-=key.length+values.get(key).length;values.delete(key);}},clear:function(){values.clear();bytes=0;}};
}
globalThis.localStorage=window.localStorage=__memoryStorage();globalThis.sessionStorage=window.sessionStorage=__memoryStorage();
` + textDecoderSrc + abortSignalSrc
