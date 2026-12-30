package routeexec

import (
	"net/url"
	"strings"

	"github.com/dop251/goja"
)

func installURLParser(vm *goja.Runtime) {
	_ = vm.Set("__parseRuntimeURL", func(call goja.FunctionCall) goja.Value {
		raw := call.Argument(0).String()
		if len(raw) > 8192 {
			panic(vm.NewTypeError("URL exceeds execution limit"))
		}
		u, err := url.Parse(raw)
		authority := err == nil && strings.HasPrefix(strings.ToLower(raw), strings.ToLower(u.Scheme)+"://")
		if err == nil && !goja.IsUndefined(call.Argument(1)) {
			relative := u.Scheme == ""
			parent, e := url.Parse(call.Argument(1).String())
			if e != nil {
				err = e
			} else {
				u = parent.ResolveReference(u)
				if relative {
					authority = strings.HasPrefix(strings.ToLower(call.Argument(1).String()), strings.ToLower(parent.Scheme)+"://")
				}
			}
		}
		if err != nil || u == nil || u.Scheme == "" || u.User != nil {
			panic(vm.NewTypeError("unsupported URL"))
		}
		u.Scheme = strings.ToLower(u.Scheme)
		http := u.Scheme == "http" || u.Scheme == "https"
		if http && u.Host == "" || !http && (!authority || u.Opaque != "" || u.Scheme == "file" || u.Scheme == "ftp" || u.Scheme == "ws" || u.Scheme == "wss") {
			panic(vm.NewTypeError("unsupported URL"))
		}
		if http && u.Path == "" {
			u.Path = "/"
		}
		search, hash := "", ""
		if u.RawQuery != "" {
			search = "?" + u.RawQuery
		}
		if u.Fragment != "" {
			hash = "#" + u.EscapedFragment()
		}
		href, origin := u.String(), u.Scheme+"://"+u.Host
		if !http {
			// Non-special hierarchical schemes have opaque origins, even with a host.
			href, origin = u.Scheme+"://"+u.Host+u.EscapedPath()+search+hash, "null"
		}
		return vm.ToValue(map[string]string{"href": href, "origin": origin, "protocol": u.Scheme + ":", "host": u.Host, "hostname": u.Hostname(), "port": u.Port(), "pathname": u.EscapedPath(), "search": search, "hash": hash})
	})
	_ = vm.Set("__queryEncode", func(s string) string {
		return strings.ReplaceAll(strings.ReplaceAll(url.QueryEscape(s), "~", "%7E"), "%2A", "*")
	})
	_ = vm.Set("__queryDecode", func(s string) string {
		v, err := url.QueryUnescape(s)
		if err != nil {
			return strings.ReplaceAll(s, "+", " ")
		}
		return v
	})
}

// A bounded URL subset for application initialization and request construction.
// Network admission remains HTTP-only; unsupported URL forms fail explicitly.
const urlObjectsSrc = `
globalThis.URLSearchParams = class URLSearchParams {
  constructor(input) {
    this.__pairs=[];this.__change=null;
    if(input instanceof URLSearchParams)this.__pairs=input.__pairs.map(p=>p.slice());
    else if(Array.isArray(input))input.forEach(p=>{if(!Array.isArray(p)||p.length!==2)throw new TypeError("invalid query pair");this.append(p[0],p[1]);});
    else if(input!=null && typeof input==="object")Object.keys(input).forEach(k=>this.append(k,input[k]));
    else if(input!=null)this.__read(String(input));
  }
  __read(text) {this.__pairs=[];text=text.replace(/^\?/,"");if(text)text.split("&").forEach(p=>{if(!p)return;var i=p.indexOf("=");this.__pairs.push([__queryDecode(i<0?p:p.slice(0,i)),__queryDecode(i<0?"":p.slice(i+1))]);});this.__check();}
  __check() {if(this.__pairs.length>256 || this.toString().length>8192)throw new RangeError("query execution limit");}
  __notify() {this.__check();if(this.__change)this.__change(this.toString());}
  append(k,v) {this.__pairs.push([String(k),String(v)]);this.__notify();}
  set(k,v) {k=String(k);v=String(v);var found=false;this.__pairs=this.__pairs.filter(p=>{if(p[0]!==k)return true;if(found)return false;p[1]=v;found=true;return true;});if(!found)this.__pairs.push([k,v]);this.__notify();}
  get(k) {var p=this.__pairs.find(p=>p[0]===String(k));return p?p[1]:null;}
  getAll(k) {return this.__pairs.filter(p=>p[0]===String(k)).map(p=>p[1]);}
  has(k,v) {return this.__pairs.some(p=>p[0]===String(k)&&(v===undefined||p[1]===String(v)));}
  delete(k,v) {this.__pairs=this.__pairs.filter(p=>!(p[0]===String(k)&&(v===undefined||p[1]===String(v))));this.__notify();}
  sort() {this.__pairs.sort((a,b)=>a[0]<b[0]?-1:a[0]>b[0]?1:0);this.__notify();}
  get size() {return this.__pairs.length;}
  toString() {return this.__pairs.map(p=>__queryEncode(p[0])+"="+__queryEncode(p[1])).join("&");}
  forEach(fn,self) {this.__pairs.forEach(p=>fn.call(self,p[1],p[0],this));}
  *entries() {for(const p of this.__pairs)yield p.slice();}
  *keys() {for(const p of this.__pairs)yield p[0];}
  *values() {for(const p of this.__pairs)yield p[1];}
  [Symbol.iterator]() {return this.entries();}
};
globalThis.URL = class URL {
  constructor(input,base) {
    var baseURL=base===undefined?undefined:
      (base!==null&&(typeof base==="object"||typeof base==="function")&&"href" in base?String(base.href):String(base));
    this.__state=__parseRuntimeURL(String(input),baseURL);
    this.__params=new URLSearchParams(this.__state.search);
    this.__params.__change=text=>this.__set("search",text?"?"+text:"");
  }
  __set(key,value) {
    value=String(value);var s=this.__state,raw;
    if(key==="href")raw=value;
    else {var n=Object.assign({},s);n[key]=value;
      if(key==="search"&&value&&value[0]!=="?")n.search="?"+value;
      if(key==="hash"&&value&&value[0]!=="#")n.hash="#"+value;
      if(key==="pathname")n.pathname=value[0]==="/"?value:"/"+value;
      raw=n.protocol+"//"+n.host+n.pathname+n.search+n.hash;
    }
    this.__state=__parseRuntimeURL(raw);this.__params.__read(this.__state.search);
  }
  get searchParams() {return this.__params;}
  toString() {return this.__state.href;}
  toJSON() {return this.href;}
};
["href","pathname","search","hash","host","protocol"].forEach(k=>Object.defineProperty(URL.prototype,k,{get:function(){return this.__state[k];},set:function(v){this.__set(k,v);}}));
["origin","hostname","port"].forEach(k=>Object.defineProperty(URL.prototype,k,{get:function(){return this.__state[k];}}));
globalThis.window.URL=globalThis.self.URL=globalThis.URL;
globalThis.window.URLSearchParams=globalThis.self.URLSearchParams=globalThis.URLSearchParams;
`
