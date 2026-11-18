package routeexec

import (
	"github.com/dop251/goja"
	"strings"
	"unicode/utf8"
)

func newExecutionRuntime() *goja.Runtime {
	vm := goja.New()
	_ = vm.Set("__decodeUTF8", func(call goja.FunctionCall) goja.Value {
		raw, ok := call.Argument(0).Export().([]uint8)
		if !ok {
			panic(vm.NewTypeError("invalid byte buffer"))
		}
		if len(raw) > 4<<20 {
			panic(vm.NewTypeError("TextDecoder input exceeds execution limit"))
		}
		if call.Argument(1).ToBoolean() && !utf8.Valid(raw) {
			panic(vm.NewTypeError("invalid UTF-8"))
		}
		s := strings.ToValidUTF8(string(raw), "\uFFFD")
		if !call.Argument(2).ToBoolean() {
			s = strings.TrimPrefix(s, "\uFEFF")
		}
		return vm.ToValue(s)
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
globalThis.queueMicrotask = function (callback) {
  if (typeof callback !== "function") throw new TypeError("callback must be a function");
  Promise.resolve().then(callback);
};
globalThis.Event = class Event {
  constructor(type, options) { this.type=String(type);this.cancelable=!!(options&&options.cancelable);this.defaultPrevented=false; }
  preventDefault() { if(this.cancelable)this.defaultPrevented=true; }
};
globalThis.EventTarget = class EventTarget {
  constructor() { this.__listeners=Object.create(null); }
  addEventListener(type,callback,options) {
    if(!callback)return;
    var list=this.__listeners[String(type)]||(this.__listeners[String(type)]=[]);
    if(!list.some(x=>x.callback===callback))list.push({callback:callback,once:!!(options&&options.once)});
  }
  removeEventListener(type,callback) {var k=String(type);this.__listeners[k]=(this.__listeners[k]||[]).filter(x=>x.callback!==callback);}
  dispatchEvent(event) {
    if(!event||typeof event.type!=="string")throw new TypeError("invalid event");
    event.target=this;
    (this.__listeners[event.type]||[]).slice().forEach(x=>{
      if(x.once)this.removeEventListener(event.type,x.callback);
      if(typeof x.callback==="function")x.callback.call(this,event);
      else if(typeof x.callback.handleEvent==="function")x.callback.handleEvent(event);
    });
    return !event.defaultPrevented;
  }
};
globalThis.TextEncoder = class TextEncoder {
  get encoding() { return "utf-8"; }
  encode(input) { return new Uint8Array(__utf8Bytes(input===undefined?"":String(input))); }
};
globalThis.TextDecoder = class TextDecoder {
  constructor(label,options) {
    label=label===undefined?"utf-8":String(label).trim().toLowerCase();
    if(!["utf-8","utf8","unicode-1-1-utf-8"].includes(label))throw new RangeError("unsupported encoding");
    this.encoding="utf-8";this.fatal=!!(options&&options.fatal);this.ignoreBOM=!!(options&&options.ignoreBOM);
  }
  decode(input,options) {
    if(options&&options.stream)throw new TypeError("streaming decode is unsupported");
    var bytes=input===undefined?new Uint8Array(0):input instanceof ArrayBuffer?new Uint8Array(input):ArrayBuffer.isView(input)?new Uint8Array(input.buffer,input.byteOffset,input.byteLength):null;
    if(!bytes)throw new TypeError("invalid byte buffer");
    return __decodeUTF8(bytes,this.fatal,this.ignoreBOM);
  }
};
`
