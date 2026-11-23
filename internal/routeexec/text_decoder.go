package routeexec

import (
	"strings"
	"unicode/utf8"

	"github.com/dop251/goja"
)

func installTextDecoder(vm *goja.Runtime) {
	_ = vm.Set("__decodeUTF8Chunk", func(call goja.FunctionCall) goja.Value {
		raw, ok := call.Argument(0).Export().([]uint8)
		if !ok || len(raw) > 4<<20 {
			panic(vm.NewTypeError("invalid or oversized TextDecoder buffer"))
		}
		fatal, stream := call.Argument(1).ToBoolean(), call.Argument(2).ToBoolean()
		var text strings.Builder
		for len(raw) > 0 {
			if !utf8.FullRune(raw) {
				if stream {
					break
				}
				if fatal {
					panic(vm.NewTypeError("invalid UTF-8"))
				}
				text.WriteRune(utf8.RuneError)
				raw = nil
				break
			}
			r, size := utf8.DecodeRune(raw)
			if r == utf8.RuneError && size == 1 && fatal {
				panic(vm.NewTypeError("invalid UTF-8"))
			}
			text.WriteRune(r)
			raw = raw[size:]
		}
		return vm.ToValue(map[string]any{"text": text.String(), "pending": append([]byte{}, raw...)})
	})
}

const textDecoderSrc = `
globalThis.TextDecoder = class TextDecoder {
  constructor(label,options) {
    label=label===undefined?"utf-8":String(label).trim().toLowerCase();
    if(!["utf-8","utf8","unicode-1-1-utf-8"].includes(label))throw new RangeError("unsupported encoding");
    this.encoding="utf-8";this.fatal=!!(options&&options.fatal);this.ignoreBOM=!!(options&&options.ignoreBOM);
    this.__pending=new Uint8Array(0);this.__stream=false;this.__bom=false;this.__bytes=0;
  }
  decode(input,options) {
    var bytes=input===undefined?new Uint8Array(0):input instanceof ArrayBuffer?new Uint8Array(input):ArrayBuffer.isView(input)?new Uint8Array(input.buffer,input.byteOffset,input.byteLength):null;
    if(!bytes)throw new TypeError("invalid byte buffer");
    if(!this.__stream){this.__pending=new Uint8Array(0);this.__bom=false;this.__bytes=0;}
    this.__stream=!!(options&&options.stream);
    this.__bytes+=bytes.length;
    if(this.__bytes>4194304){this.__stream=false;throw new RangeError("TextDecoder input exceeds execution limit");}
    var combined=new Uint8Array(this.__pending.length+bytes.length);
    combined.set(this.__pending);combined.set(bytes,this.__pending.length);
    var decoded;
    try{decoded=__decodeUTF8Chunk(combined,this.fatal,this.__stream);}
    catch(error){this.__stream=false;this.__pending=new Uint8Array(0);throw error;}
    this.__pending=new Uint8Array(decoded.pending);
    var text=decoded.text;
    if(text.length&&!this.__bom){this.__bom=true;if(!this.ignoreBOM&&text.charCodeAt(0)===65279)text=text.slice(1);}
    return text;
  }
};
`
