package routeexec

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/dop251/goja"
)

var ErrDependencyPending = errors.New("execution awaits a downloaded module dependency")

// Dependencies are selected by observed bootstrap/load calls, never by walking
// every cached module. The VM does not download or invent missing chunk bodies.
func executeTurbopack(vm *goja.Runtime, opts ExecOptions) (Result, error) {
	root, _ := url.Parse(opts.SourceURL)
	loaded := map[string]bool{opts.SourceURL: true}
	count, size := 0, 0
	var requestedChunks []Chunk
	chunkSeen := map[string]bool{}
	missingDependency := false
	var runtimeBase *url.URL
	baseChecked := false
	_ = vm.Set("__turboSourceURL", opts.SourceURL)
	_ = vm.Set("__observedTurboAssetSuffix", func() string {
		value := vm.Get("self").ToObject(vm).Get("TURBOPACK_ASSET_SUFFIX")
		if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
			value = vm.Get("TURBOPACK_ASSET_SUFFIX")
		}
		if value != nil && !goja.IsUndefined(value) && !goja.IsNull(value) {
			return value.String()
		}
		if !baseChecked {
			runtimeBase = observedTurboBase(vm, root, opts.Modules)
			baseChecked = true
		}
		if runtimeBase != nil {
			if runtimeBase.RawQuery != "" || runtimeBase.ForceQuery {
				return "?" + runtimeBase.RawQuery
			}
			return ""
		}
		// A standalone emitted module uses its own script URL. Conflicting
		// downloaded runtime contexts must not silently select a suffix.
		for _, body := range opts.Modules {
			if strings.Contains(string(body), "TURBOPACK_ASSET_SUFFIX") {
				panic(vm.NewTypeError("Turbopack asset suffix lacks unambiguous runtime context"))
			}
		}
		if root != nil && (root.RawQuery != "" || root.ForceQuery) {
			return "?" + root.RawQuery
		}
		return ""
	})
	_ = vm.Set("__loadObservedTurboChunk", func(call goja.FunctionCall) goja.Value {
		path := call.Argument(0).String()
		if len(path) > 8192 || root == nil || root.Host == "" {
			panic(vm.NewTypeError("Turbopack chunk lacks observed source context"))
		}
		ref, err := url.Parse(path)
		if err != nil || ref.User != nil {
			panic(vm.NewTypeError("invalid Turbopack chunk path"))
		}
		key := ""
		if ref.IsAbs() || strings.HasPrefix(path, "/") || strings.HasPrefix(path, ".") {
			resolved := root.ResolveReference(ref)
			if resolved.Scheme != root.Scheme || resolved.Host != root.Host {
				panic(vm.NewTypeError("Turbopack chunk is outside observed origin"))
			}
			key = resolved.String()
		} else {
			// Internal chunk paths omit the deployment base. Resolve only when
			// exactly one already downloaded same-origin URL proves that mapping.
			for candidate := range opts.Modules {
				u, e := url.Parse(candidate)
				if e == nil && u.Scheme == root.Scheme && u.Host == root.Host && u.User == nil && strings.HasSuffix(u.EscapedPath(), "/"+ref.EscapedPath()) && u.RawQuery == ref.RawQuery {
					if key != "" && key != candidate {
						panic(vm.NewTypeError("ambiguous Turbopack chunk mapping"))
					}
					key = candidate
				}
			}
			if key == "" {
				if !baseChecked {
					runtimeBase = observedTurboBase(vm, root, opts.Modules)
					baseChecked = true
				}
				if runtimeBase != nil {
					key = observedTurboChunkURL(runtimeBase, path)
				}
			}
		}
		if key != "" && loaded[key] {
			return goja.Undefined()
		}
		body, ok := opts.Modules[key]
		if !ok {
			missingDependency = true
			if key != "" && opts.OnDependency != nil {
				opts.OnDependency(key)
			}
			if key != "" && opts.OnDependencyFrom != nil {
				parent := opts.SourceURL
				if !goja.IsUndefined(call.Argument(1)) {
					parent = call.Argument(1).String()
				}
				opts.OnDependencyFrom(parent, key)
			}
			if key != "" && !chunkSeen[key] {
				chunkSeen[key] = true
				requestedChunks = append(requestedChunks, Chunk{Path: key, Source: "exec"})
			}
			panic(vm.NewTypeError("Turbopack dependency is not downloaded: " + path))
		}
		count++
		size += len(body)
		if count > opts.MaxDependencyModules || size > opts.MaxDependencyBytes || len(body) > opts.MaxSourceBytes {
			if opts.OnLimit != nil {
				opts.OnLimit("module_dependency_limit")
			}
			panic(vm.NewTypeError("Turbopack dependency execution limit"))
		}
		loaded[key] = true
		previous := vm.Get("__turboSourceURL")
		_ = vm.Set("__turboSourceURL", key)
		defer vm.Set("__turboSourceURL", previous)
		if _, err := vm.RunScript(key, string(body)); err != nil {
			panic(err)
		}
		return goja.Undefined()
	})
	_, err := vm.RunString(turbopackLoaderSrc)
	if err == nil {
		err = drainExecutionTasks(vm)
	}
	if err != nil {
		if mediaErr := executionEnvironmentError(vm); mediaErr != nil {
			err = fmt.Errorf("%w: %v", mediaErr, err)
		}
	}
	reportRuntimeState(vm, opts)
	result := Result{Requests: capturedRequests(vm, opts), Chunks: requestedChunks}
	if err != nil {
		if missingDependency && strings.Contains(err.Error(), "Turbopack dependency is not downloaded:") {
			return result, fmt.Errorf("%w: %v", ErrDependencyPending, err)
		}
		return result, fmt.Errorf("execute Turbopack bootstrap: %w", err)
	}
	if err := executionAsyncError(vm); err != nil {
		if missingDependency && strings.Contains(err.Error(), "Turbopack dependency is not downloaded:") {
			return result, fmt.Errorf("%w: %v", ErrDependencyPending, err)
		}
		return result, err
	}
	if vm.Get("__turboEntryCount").ToInteger() == 0 {
		return result, fmt.Errorf("%w: Turbopack registration has no observed runtimeModuleIds", ErrSkipExec)
	}
	return result, nil
}

// The registration grammar and context names follow Turbopack's official
// runtime-types/runtime-utils. Unsupported context operations fail explicitly.
const turbopackPrelude = `
Object.defineProperty(self,"TURBOPACK",{configurable:true,get:function(){return globalThis.TURBOPACK;},set:function(value){globalThis.TURBOPACK=value;}});
`

const turbopackLoaderSrc = `
var __turboFactories=new Map(), __turboOrigins=new Map(), __turboCache=new Map(), __turboBootstraps=[], __turboEntryCount=0, __turboInstantiated=0;
function __turboRegister(chunk) {
  // Older production builds put an entry-only bootstrap object directly in
  // the queue; newer builds wrap it in [undefined, runtimeParams].
  if(chunk && !Array.isArray(chunk) && Array.isArray(chunk.runtimeModuleIds) && Array.isArray(chunk.otherChunks))chunk=[undefined,chunk];
  if(!Array.isArray(chunk))throw new TypeError("unsupported Turbopack registration");
  var pending=[];
  function factories(items,depth) {
    if(depth>16)throw new RangeError("Turbopack registration nesting limit");
    for(const item of items) {
      if(Array.isArray(item)){factories(item,depth+1);continue;}
      if(typeof item==="string"||typeof item==="number"){pending.push(item);continue;}
      if(typeof item==="function") {
        if(!pending.length)throw new TypeError("Turbopack factory lacks module id");
        for(const id of pending) {
          if(__turboFactories.size>=4096)throw new RangeError("Turbopack factory limit");
          if(!__turboFactories.has(id)){__turboFactories.set(id,item);__turboOrigins.set(id,__turboSourceURL);}
        }
        pending=[];continue;
      }
      if(item && Array.isArray(item.runtimeModuleIds) && Array.isArray(item.otherChunks)) {
        if(__turboBootstraps.length>=256)throw new RangeError("Turbopack bootstrap limit");
        __turboBootstraps.push(item);continue;
      }
      throw new TypeError("unsupported Turbopack registration item");
    }
  }
  factories(chunk.slice(1),0);
  if(pending.length)throw new TypeError("Turbopack module ids lack factory");
}
function __turboModule(id) {
  if(__turboCache.has(id)) {
    var cached=__turboCache.get(id);if(cached.error)throw cached.error;return cached;
  }
  var factory=__turboFactories.get(id);
  if(typeof factory!=="function")throw new Error("Turbopack module is not registered: "+id);
  if(++__turboInstantiated>512)throw new RangeError("Turbopack module execution limit");
  var module={id:id,exports:{},error:null};__turboCache.set(id,module);
  function destination(other) {
    if(other===undefined || other===id)return module;
    if(!__turboCache.has(other))__turboCache.set(other,{id:other,exports:{},error:null});
    return __turboCache.get(other);
  }
  var context={m:module,e:module.exports,g:globalThis,c:__turboCache,
    r:function(other){return __turboModule(other).exports;},
    // Async loader modules export a function receiving the parent's ESM
    // importer. Preserve its Promise/rejection and load only its chosen chunks.
    A:function(other){return this.r(other)(this.i.bind(this));},
    f:function(ids,mode){
      if(!Array.isArray(ids)||ids.length%2)throw new TypeError("unsupported Turbopack module context");
      var map=new Map(), owner=this;
      for(var i=0;i<ids.length;i+=2)map.set(String(ids[i]),ids[i+1]);
      function lookup(name){
        name=String(name).split("?")[0];
        if(!map.has(name)){var error=new Error("Cannot find context module: "+name);error.code="MODULE_NOT_FOUND";throw error;}
        return map.get(name);
      }
      function load(name){
        var entry=lookup(name);
        if(typeof entry==="function")return entry();
        if(mode===undefined||mode===0)return entry===undefined?{}:owner.r(entry);
        if(mode===1)return Promise.resolve().then(()=>entry===undefined?{}:owner.i(entry));
        throw new TypeError("unsupported Turbopack async-loader context");
      }
      load.keys=()=>Array.from(map.keys());
      load.resolve=name=>{var entry=lookup(name);return typeof entry==="function"?entry():entry;};
      load.import=name=>Promise.resolve().then(()=>load(name));
      return load;
    },
    i:function(other){
      var value=__turboModule(other).exports;
      if(value&&value.__esModule)return value;
      var ns={default:value};
      if(value!=null)Object.keys(value).forEach(k=>{if(k!=="default")Object.defineProperty(ns,k,{enumerable:true,get:()=>value[k]});});
      return ns;
    },
    s:function(bindings,other){
      var target=destination(other).exports;
      Object.defineProperty(target,"__esModule",{value:true,configurable:true});
      if(Array.isArray(bindings)) {
        for(var i=0;i<bindings.length;) {
          var name=bindings[i++], binding=bindings[i++], descriptor={enumerable:true,configurable:true};
          if(binding===0)descriptor.value=bindings[i++];
          else if(typeof binding==="function") {
            descriptor.get=binding;
            if(typeof bindings[i]==="function")descriptor.set=bindings[i++];
          } else throw new TypeError("unsupported Turbopack export binding");
          Object.defineProperty(target,name,descriptor);
        }
      } else if(bindings && typeof bindings==="object") {
        Object.keys(bindings).forEach(k=>Object.defineProperty(target,k,{enumerable:true,configurable:true,get:bindings[k]}));
      } else throw new TypeError("unsupported Turbopack exports");
    },
    // Compact named re-exports follow the observed Turbopack runtime's S
    // contract: source, name pairs (or comma pairs), zero-delimited groups.
    S:function(groups,other){
      if(!Array.isArray(groups))throw new TypeError("invalid Turbopack re-exports");
      var bindings=[],offset=0;
      function binding(name,source,key){
        if(typeof name!=="string"||typeof key!=="string")throw new TypeError("invalid re-export name");
        var descriptor=Object.getOwnPropertyDescriptor(source,key);
        if(descriptor&&"value" in descriptor)bindings.push(name,0,descriptor.value);
        else bindings.push(name,descriptor&&descriptor.get?descriptor.get:()=>source[key]);
      }
      while(offset<groups.length){
        var source=groups[offset++],start=offset;
        while(offset<groups.length&&groups[offset]!==0)offset++;
        var names=groups.slice(start,offset);offset++;
        source=typeof source==="string"||typeof source==="number"?this.i(source):source;
        if(source===null||(typeof source!=="object"&&typeof source!=="function"))throw new TypeError("invalid re-export source");
        if(names.length===1&&typeof names[0]==="string")names=names[0].split(",");
        if(names.length%2)throw new TypeError("invalid re-export pairs");
        for(var index=0;index<names.length;index+=2)binding(names[index],source,names[index+1]);
      }
      this.s(bindings,other);
    },
    v:function(value,other){destination(other).exports=value;},
    n:function(value,other){destination(other).exports=value;},
    // The emitted browser runtime's q exports the asset string plus its
    // deployment suffix. It neither resolves the path nor requests the asset.
    q:function(value,other){destination(other).exports=String(value)+__observedTurboAssetSuffix();},
    l:function(chunk){__turboLoad(chunk,__turboOrigins.get(id));return Promise.resolve();},
    L:function(chunk){
      if(Array.isArray(chunk)) {
        if(chunk.length!==3||typeof chunk[0]!=="string"||!Array.isArray(chunk[1])||!Array.isArray(chunk[2]))throw new TypeError("unsupported merged Turbopack chunk");
        // The first field is the actual merged request URL. Component paths
        // are not multiplied into speculative requests.
        chunk=chunk[0];
      }
      if(typeof chunk!=="string")throw new TypeError("unsupported Turbopack chunk URL");
      __turboLoad(chunk,__turboOrigins.get(id));return Promise.resolve();
    }
  };
  context=new Proxy(context,{get:function(target,key){
    if(key in target)return target[key];
    throw new TypeError("unsupported Turbopack context operation: "+String(key));
  }});
  try {factory.call(module.exports,context,module,module.exports);} catch(error){module.error=error;throw error;}
  return module;
}
function __turboLoad(chunk,parent) {
  var path=typeof chunk==="string"?chunk:chunk&&chunk.path;
  if(typeof path!=="string"||!path)throw new TypeError("unsupported Turbopack chunk reference");
  __loadObservedTurboChunk(path,parent);
}
var __turboInitial=globalThis.TURBOPACK.slice();
globalThis.TURBOPACK={push:function(chunk){__turboRegister(chunk);}};
for(const chunk of __turboInitial)__turboRegister(chunk);
for(var __bootIndex=0;__bootIndex<__turboBootstraps.length;__bootIndex++) {
  const boot=__turboBootstraps[__bootIndex];
  for(const chunk of boot.otherChunks)__turboLoad(chunk);
  for(const id of boot.runtimeModuleIds) {
    if(__turboEntryCount>=256)throw new RangeError("Turbopack entry execution limit");
    __turboModule(id);__turboEntryCount++;
  }
}
`
