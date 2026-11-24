package routeexec

import (
	"net/url"
	"strings"

	"github.com/dop251/goja"
)

// Resolve only observed module bodies. Module count/bytes bound transformation
// work in addition to the VM's shared execution deadline. Cycles use the partial
// exports cache, like CommonJS. Real dependency errors are never replaced by a stub.
func installModuleResolver(vm *goja.Runtime, opts ExecOptions) error {
	root, err := url.Parse(opts.SourceURL)
	if err != nil || root.Host == "" {
		return nil
	}
	fallback, _ := goja.AssertFunction(vm.Get("__require"))
	imports := observedImportMap(opts)
	makeImportValue, err := vm.RunString(`(function(require){return function(id){return Promise.resolve().then(function(){return require(id);});};})`)
	if err != nil {
		return err
	}
	makeImport, _ := goja.AssertFunction(makeImportValue)
	cache := map[string]*goja.Object{}
	count, size := 0, 0
	limitReported := false
	var resolve func(string, string) goja.Value
	resolve = func(parent, id string) goja.Value {
		if target, mapped := imports.resolve(parent, id); mapped {
			if target == "" {
				panic(vm.NewTypeError("import map blocks module: " + id))
			}
			id = target
		}
		baseURL, _ := url.Parse(parent)
		ref, e := url.Parse(id)
		if e != nil || baseURL == nil || !(strings.HasPrefix(id, ".") || strings.HasPrefix(id, "/") || ref.IsAbs()) {
			v, e := fallback(goja.Undefined(), vm.ToValue(id))
			if e != nil {
				panic(e)
			}
			return v
		}
		u := baseURL.ResolveReference(ref)
		body, ok := opts.Modules[u.String()]
		if !ok || u.Scheme != root.Scheme || u.Host != root.Host {
			if !ok && u.Scheme == root.Scheme && u.Host == root.Host && opts.OnDependency != nil {
				opts.OnDependency(u.String())
			}
			v, e := fallback(goja.Undefined(), vm.ToValue(id))
			if e != nil {
				panic(e)
			}
			return v
		}
		if mod := cache[u.String()]; mod != nil {
			return mod.Get("exports")
		}
		count++
		size += len(body)
		if count > 16 || size > 4<<20 {
			if opts.OnLimit != nil && !limitReported {
				opts.OnLimit("module_dependency_limit")
				limitReported = true
			}
			v, e := fallback(goja.Undefined(), vm.ToValue(id))
			if e != nil {
				panic(e)
			}
			return v
		}
		cjs, e := esmToCJSWithURL(body, u.String())
		if e != nil {
			panic(vm.NewGoError(e))
		}
		mod := vm.NewObject()
		_ = mod.Set("exports", vm.NewObject())
		cache[u.String()] = mod
		value, e := vm.RunScript(u.String(), "(function(exports,module,require,__import){"+string(cjs)+"\n})")
		if e != nil {
			panic(e)
		}
		fn, _ := goja.AssertFunction(value)
		require := vm.ToValue(func(call goja.FunctionCall) goja.Value { return resolve(u.String(), call.Argument(0).String()) })
		importer, e := makeImport(goja.Undefined(), require)
		if e != nil {
			panic(e)
		}
		if _, e = fn(goja.Undefined(), mod.Get("exports"), mod, require, importer); e != nil {
			panic(e)
		}
		return mod.Get("exports")
	}
	if err := vm.Set("__require", func(call goja.FunctionCall) goja.Value { return resolve(root.String(), call.Argument(0).String()) }); err != nil {
		return err
	}
	importer, err := makeImport(goja.Undefined(), vm.Get("__require"))
	if err != nil {
		return err
	}
	return vm.Set("__import", importer)
}
