package routeexec

import (
	"crypto/rand"
	"github.com/dop251/goja"
	"io"
)

func installBrowserRandom(vm *goja.Runtime) error {
	if err := vm.Set("__secureRandomBytes", func(n int) []byte {
		if n < 0 || n > 65536 {
			panic(vm.NewTypeError("QuotaExceededError"))
		}
		b := make([]byte, n)
		if _, e := io.ReadFull(rand.Reader, b); e != nil {
			panic(vm.NewGoError(e))
		}
		return b
	}); err != nil {
		return err
	}
	_, err := vm.RunScript("basecrawler:crypto", `(function(){const C=Uint8Array,P=Object.getPrototypeOf(C.prototype),get=function(k,v){return Object.getOwnPropertyDescriptor(P,k).get.call(v);};globalThis.crypto={getRandomValues:function(view){if(!ArrayBuffer.isView(view))throw new TypeError("TypeMismatchError");var tag=get(Symbol.toStringTag,view);if(!/^(?:Uint8|Uint8Clamped|Uint16|Uint32|Int8|Int16|Int32|BigInt64|BigUint64)Array$/.test(tag))throw new TypeError("TypeMismatchError");var length=get("byteLength",view);if(length>65536){var e=new Error("random quota exceeded");e.name="QuotaExceededError";throw e;}var bytes=__secureRandomBytes(length),target=new C(get("buffer",view),get("byteOffset",view),length);for(var i=0;i<target.length;i++)target[i]=bytes[i];return view;}};window.crypto=crypto;})();`)
	return err
}
