package routeexec

// Only request construction is emulated. No response or network is fabricated.
const requestObjectsSrc = `
// Capture the built-in serializer before target code can replace it.
var __encodeSearchParamsBody=(function(Constructor,serialize){
  return function(body){return body instanceof Constructor?serialize.call(body):null;};
})(URLSearchParams,URLSearchParams.prototype.toString);
globalThis.Headers = class Headers {
  constructor(init) {
    this.__values=Object.create(null);
    if(init instanceof Headers)init.forEach((v,k)=>this.set(k,v));
    else if(Array.isArray(init))init.forEach(pair=>{
      if(!Array.isArray(pair)||pair.length!==2)throw new TypeError("invalid header pair");
      this.append(pair[0],pair[1]);
    });
    else if(init!=null)Object.keys(init).forEach(k=>this.set(k,init[k]));
  }
  __name(name) {
    name=String(name).toLowerCase();
    if(!/^[!#$%&'*+.^_\x60|~0-9a-z-]+$/.test(name))throw new TypeError("invalid header name");
    return name;
  }
  set(name,value) {
    name=this.__name(name);value=String(value).trim();
    if(/[\r\n\x00]/.test(value))throw new TypeError("invalid header value");
    if(value.length>8192 || (!(name in this.__values)&&Object.keys(this.__values).length>=64)) {
      __captureRequestLimited=true;throw new RangeError("header capture limit");
    }
    this.__values[name]=value;
  }
  append(name,value) {name=this.__name(name);this.set(name,this.has(name)?this.get(name)+", "+String(value):value);}
  get(name) {name=this.__name(name);return name in this.__values?this.__values[name]:null;}
  has(name) {return this.__name(name) in this.__values;}
  delete(name) {delete this.__values[this.__name(name)];}
  forEach(callback,self) {Object.keys(this.__values).sort().forEach(k=>callback.call(self,this.__values[k],k,this));}
  *entries() {for(const k of Object.keys(this.__values).sort())yield [k,this.__values[k]];}
  *keys() {for(const pair of this.entries())yield pair[0];}
  *values() {for(const pair of this.entries())yield pair[1];}
  [Symbol.iterator]() {return this.entries();}
};
globalThis.Request = class Request {
  constructor(input,options) {
    options=options||{};
    if(input instanceof URL)input=input.href;
    if(input instanceof Request) {
      this.url=input.url;this.method=input.method;this.headers=new Headers(input.headers);this.signal=input.signal;this.__body=input.__body;
    } else {
      if(typeof input!=="string")throw new TypeError("unsupported request target");
      this.url=input;this.method="GET";this.headers=new Headers();
    }
    if(options.method!==undefined)this.method=String(options.method).toUpperCase();
    if(options.headers!==undefined)this.headers=new Headers(options.headers);
    if(options.signal!==undefined)this.signal=options.signal;
    if(options.body!==undefined)this.__body=options.body;
    var encoded=__encodeSearchParamsBody(this.__body);
    if(encoded!==null){
      this.__body=encoded;
      if(!this.headers.has("content-type"))this.headers.set("content-type","application/x-www-form-urlencoded;charset=UTF-8");
    }
    if(this.signal!=null&&!(this.signal instanceof AbortSignal))throw new TypeError("invalid request signal");
  }
  clone() {return new Request(this);}
};
globalThis.window.Headers=globalThis.self.Headers=globalThis.Headers;
globalThis.window.Request=globalThis.self.Request=globalThis.Request;
`
