package routeexec

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/dop251/goja"
	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/parse"
)

func installRequestContext(vm *goja.Runtime, opts ExecOptions) error {
	_ = vm.Set("__resolveNavigation", func(call goja.FunctionCall) goja.Value {
		if text, ok := call.Argument(0).Export().(string); ok {
			return vm.ToValue(text)
		}
		if object, ok := call.Argument(0).Export().(map[string]any); ok {
			if text, valid := parse.ResolveNextURLObject(object); valid {
				return vm.ToValue(text)
			}
		}
		return goja.Undefined()
	})
	if err := installHTTPResponses(vm, opts); err != nil {
		return err
	}
	u, err := url.Parse(opts.DocumentURL)
	if err != nil || u.Host == "" || (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) {
		return nil
	}
	location := vm.NewObject()
	current := *u
	setLocation := func(next *url.URL) {
		for key, value := range virtualLocationValues(next) {
			_ = location.Set(key, value)
		}
	}
	setLocation(&current)
	old := vm.Get("location").ToObject(vm)
	_ = location.Set("assign", old.Get("assign"))
	_ = location.Set("replace", old.Get("replace"))
	if err := vm.Set("location", location); err != nil {
		return err
	}
	window := vm.Get("window").ToObject(vm)
	_ = window.Set("location", location)
	if err := vm.Set("__setVirtualLocation", func(call goja.FunctionCall) goja.Value {
		target, ok := call.Argument(0).Export().(string)
		if !ok || target == "" {
			return goja.Undefined()
		}
		reference, err := url.Parse(target)
		if err != nil {
			return goja.Undefined()
		}
		next := current.ResolveReference(reference)
		if next.Host == "" || (next.Scheme != "http" && next.Scheme != "https") {
			return goja.Undefined()
		}
		current = *next
		setLocation(&current)
		return vm.ToValue(current.String())
	}); err != nil {
		return err
	}
	_ = vm.Set("__initialInteractionNavigation", current.String())
	return nil
}

func virtualLocationValues(u *url.URL) map[string]string {
	protocol := strings.ToLower(u.Scheme) + ":"
	hostname := strings.ToLower(u.Hostname())
	port := u.Port()
	if strings.EqualFold(u.Scheme, "http") && port == "80" || strings.EqualFold(u.Scheme, "https") && port == "443" {
		port = ""
	}
	host := hostname
	if strings.Contains(hostname, ":") {
		host = "[" + hostname + "]"
	}
	if port != "" {
		host += ":" + port
	}
	pathname := u.EscapedPath()
	if pathname == "" {
		pathname = "/"
	}
	search := ""
	if u.RawQuery != "" || u.ForceQuery {
		search = "?" + u.RawQuery
	}
	hash := ""
	if u.Fragment != "" || u.RawFragment != "" {
		hash = "#" + u.EscapedFragment()
	}
	return map[string]string{
		"href": u.String(), "protocol": protocol, "host": host, "hostname": hostname,
		"port": port, "pathname": pathname, "search": search, "hash": hash,
		"origin": protocol[:len(protocol)-1] + "://" + host,
	}
}

// Capture calls actually reached by bounded execution. No network is performed
// in the VM and no response payload is fabricated to explore additional paths.
const requestCaptureSrc = urlObjectsSrc + requestObjectsSrc + httpResponseSrc + `
var __capturedRequests = [];
var __timerRequestProgressSeen = new Set();
var __captureRequestLimited=false;
var __pendingFetchReads=0;
function __observedFetchResult(record,signal){
 var input=record&&typeof __lookupHTTPResponse==="function"?__lookupHTTPResponse(record.Method,record.Raw,record.Headers):null;
 if(input)return Promise.resolve().then(()=>{if(signal&&signal.aborted)throw signal.reason;return __downloadedResponse(input,signal);});
 var state={waiting:false,aborted:false};
 class PendingFetch extends Promise {
  static get [Symbol.species](){return Promise;}
  then(resolve,reject){if(!state.waiting&&!state.aborted){state.waiting=true;__pendingFetchReads++;if(record&&typeof __awaitHTTPResponse==="function")__awaitHTTPResponse(record.Method,record.Raw,record.Headers);}return super.then(resolve,reject);}
 }
 return new PendingFetch((resolve,reject)=>{if(signal)__onAbort(signal,()=>{state.aborted=true;if(state.waiting){state.waiting=false;__pendingFetchReads--;}if(record)record.Cancelled=true;reject(signal.reason);});});
}
function __captureRequest(method, target, headers, kind, transition) {
  if(typeof __cookieContextPending==="function"&&__cookieContextPending())return;
  if(typeof target!=="string")return;
  if(kind==="navigation"&&transition!==false){
    if(typeof __interactionNavigationKey==="function"){
      var navigation=__interactionNavigationKey(target);
      if(navigation&&(navigation!==__initialInteractionNavigation||__interactionNavigations.size)){
        if(__initialInteractionNavigation)__interactionNavigations.add(__initialInteractionNavigation);
        __interactionRecordNavigation(navigation);
      }
    }
    if(typeof __setVirtualLocation==="function")__setVirtualLocation(target);
  }
  if(target.length>8192 || __capturedRequests.length>=256){__captureRequestLimited=true;return;}
  var h={};
  if(headers instanceof Headers) {
    headers.forEach(function(v,k){h[k]=v;});
  } else if(Array.isArray(headers)) {
    new Headers(headers).forEach(function(v,k){h[k]=v;});
  } else if(headers && typeof headers==="object") {
    Object.keys(headers).slice(0,64).forEach(function(k){if(typeof headers[k]==="string")h[k]=headers[k];});
  }
  Object.keys(h).forEach(function(k){if(k.toLowerCase()==="cookie")delete h[k];});
  var record={Raw:target,Method:String(method||"GET").toUpperCase(),Headers:h,Kind:kind||""};__capturedRequests.push(record);
  var progressKey=JSON.stringify([record.Method,target,Object.keys(h).sort().map(k=>[k.toLowerCase(),h[k]])]);
  if(!__timerRequestProgressSeen.has(progressKey)){__timerRequestProgressSeen.add(progressKey);if(typeof __timerClock==="number")__timerProgressClock=__timerClock;}
  return record;
}
globalThis.fetch = function(target, options) {
	var signal=options&&options.signal!==undefined?options.signal:target instanceof Request?target.signal:null;
	if(signal!=null&&!(signal instanceof AbortSignal))return Promise.reject(new TypeError("invalid fetch signal"));
	if(signal&&signal.aborted)return Promise.reject(signal.reason);
	var record;
	if(target instanceof URL)target=target.href;
  if(target instanceof Request) {
    record=__captureRequest(options&&options.method!==undefined?options.method:target.method,target.url,
      options&&options.headers!==undefined?options.headers:target.headers);
  } else if(typeof target==="string")record=__captureRequest(options&&options.method,target,options&&options.headers);
  if(record&&signal)__onAbort(signal,()=>{record.Cancelled=true;});
  var body=options&&options.body!==undefined?options.body:target instanceof Request?target.__body:undefined;
  if(record){
    var encoded=__encodeSearchParamsBody(body);
    if(encoded!==null){
      body=encoded;
      if(!Object.keys(record.Headers).some(k=>k.toLowerCase()==="content-type"))record.Headers["content-type"]="application/x-www-form-urlencoded;charset=UTF-8";
    }
  }
  if(record&&typeof body==="string") {
    if(body.length<=65536)record.RequestBody=body;else __captureRequestLimited=true;
  }
  if(typeof __observedDocumentFetch!=="undefined"&&__observedDocumentFetch)return __observedFetchResult(record,signal);
  return __stub;
};
globalThis.window.fetch=globalThis.self.fetch=globalThis.fetch;
globalThis.XMLHttpRequest = function(){this.__headers={};};
globalThis.XMLHttpRequest.prototype.open=function(method,target){this.__method=method;this.__target=target;};
globalThis.XMLHttpRequest.prototype.setRequestHeader=function(name,value){this.__headers[String(name)]=String(value);};
globalThis.XMLHttpRequest.prototype.send=function(body){var r=__captureRequest(this.__method,this.__target,this.__headers);if(r&&typeof body==="string"){if(body.length<=65536)r.RequestBody=body;else __captureRequestLimited=true;}};
globalThis.window.XMLHttpRequest=globalThis.XMLHttpRequest;
globalThis.location.assign=function(target){__captureRequest("GET",target,undefined,"navigation");};
globalThis.location.replace=function(target){__captureRequest("GET",target,undefined,"navigation");};
globalThis.history={pushState:function(state,title,target){__captureRequest("GET",target,undefined,"navigation");},replaceState:function(state,title,target){__captureRequest("GET",target,undefined,"navigation");}};
globalThis.window.history=globalThis.history;
var __nextRouter={};
["push","replace","prefetch"].forEach(function(name){__nextRouter[name]=function(target){__captureRequest("GET",__resolveNavigation(target),undefined,"navigation",name!=="prefetch");};});
var __nextRouterModule={default:__nextRouter,useRouter:function(){return __nextRouter;},redirect:function(target){__captureRequest("GET",__resolveNavigation(target),undefined,"navigation");},permanentRedirect:function(target){__captureRequest("GET",__resolveNavigation(target),undefined,"navigation");}};
`

func capturedRequests(vm *goja.Runtime, opts ExecOptions) []base.Request {
	if vm.Get("__captureRequestLimited").ToBoolean() && opts.OnLimit != nil {
		opts.OnLimit("request_capture_limit")
	}
	v, err := vm.RunString("JSON.stringify(__capturedRequests.filter(request=>!request.Cancelled))")
	if err != nil {
		return nil
	}
	var requests []base.Request
	if json.Unmarshal([]byte(v.String()), &requests) != nil {
		return nil
	}
	var out []base.Request
	seen := map[string]bool{}
	for _, request := range requests {
		if request.RequestBody != nil && len(*request.RequestBody) > 65536 {
			request.RequestBody = nil
			if opts.OnLimit != nil {
				opts.OnLimit("request_capture_limit")
			}
		}
		u, err := url.Parse(request.Raw)
		if err != nil || request.Raw == "" || strings.ContainsAny(request.Raw, "\r\n") || u.User != nil || (u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		if opts.DocumentURL != "" {
			context := opts.DocumentBase
			if context == "" {
				context = opts.DocumentURL
			}
			if parent, err := url.Parse(context); err == nil && parent.Host != "" {
				u = parent.ResolveReference(u)
				request.Raw = u.String()
			}
		}
		switch request.Method {
		case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
		default:
			continue
		}
		request.Source, request.Evidence = "js-exec:request", "executed-request-call"
		if request.Kind == "navigation" {
			request.Source, request.Evidence = "js-exec:navigation", "executed-navigation-call"
		}
		headers := http.Header{}
		for key, value := range request.Headers {
			headers.Set(key, value)
		}
		if headers.Get("Rsc") == "1" {
			request.Kind = "rsc"
		}
		encoded, _ := json.Marshal(request.Headers)
		payload, _ := json.Marshal(request.RequestBody)
		key := request.Method + " " + request.Raw + " " + string(encoded) + " " + request.Kind + " " + string(payload)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, request)
	}
	return out
}
