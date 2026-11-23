package routeexec

import "testing"

func TestStreamingTextDecoderBoundaries(t *testing.T) {
	vm := newExecutionRuntime()
	_, err := vm.RunString(`globalThis.window=globalThis.self={};` + webAPIsSrc + `
const text="\uFEFFa\u4e2d\u6587\u{1F600}";const bytes=new TextEncoder().encode(text);
for(let split=0;split<=bytes.length;split++){
 const decoder=new TextDecoder();let result=decoder.decode(bytes.subarray(0,split),{stream:true});
 result+=decoder.decode(bytes.subarray(split),{stream:true});result+=decoder.decode();
 if(result!==text.slice(1))throw Error("split "+split+": "+result);
 if(decoder.decode(bytes)!==text.slice(1))throw Error("reuse");
}
const one=new TextDecoder();let result="";for(const byte of bytes)result+=one.decode(new Uint8Array([byte]),{stream:true});result+=one.decode();if(result!==text.slice(1))throw Error("single byte chunks");
if(new TextDecoder("utf-8",{ignoreBOM:true}).decode(bytes)!==text)throw Error("BOM");
if(new TextDecoder().decode(new Uint8Array([255,255]))!=="\uFFFD\uFFFD")throw Error("invalid sequence grouping");
const truncated=new TextDecoder();if(truncated.decode(new Uint8Array([240,159]),{stream:true})!==""||truncated.decode()!=="\uFFFD")throw Error("flush");
const fatal=new TextDecoder("utf-8",{fatal:true});fatal.decode(new Uint8Array([240]),{stream:true});let failed=false;try{fatal.decode()}catch(e){failed=true}if(!failed||fatal.decode(new Uint8Array([65]))!=="A")throw Error("fatal/reset");
if(new TextDecoder().decode(new DataView(new Uint8Array([88,65,89]).buffer,1,1))!=="A")throw Error("view bounds");
`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestByteStringBase64APIs(t *testing.T) {
	vm := newExecutionRuntime()
	_, err := vm.RunString(`globalThis.window=globalThis.self={};` + webAPIsSrc + `
if(btoa("\x00\xFF")!=="AP8="||atob(" A P8\n")!=="\x00\xFF")throw Error("roundtrip");
for(const input of ["a","a===","AA=","%%"]){let failed=false;try{atob(input)}catch(e){failed=true}if(!failed)throw Error("invalid base64 accepted");}
let failed=false;try{btoa("\u4e2d")}catch(e){failed=true}if(!failed)throw Error("Unicode accepted as bytes");
`)
	if err != nil {
		t.Fatal(err)
	}
}
