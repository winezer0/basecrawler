package routeexec

import (
	"fmt"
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
	makeImportValue, err := vm.RunString(`(function(require,parent){return function(id){var raw=String(id);__imports.push(/^(?:\.|\/|[a-zA-Z][a-zA-Z0-9+.-]*:)/.test(raw)?new URL(raw,parent).href:raw);return Promise.resolve().then(function(){return require(id);});};})`)
	if err != nil {
		return err
	}
	makeImport, _ := goja.AssertFunction(makeImportValue)
	cache := map[string]*goja.Object{}
	// The entry is already being evaluated outside resolve. A dependency which
	// imports it must see that same partial exports object, not a second entry.
	if entry, ok := vm.Get("__module").(*goja.Object); ok {
		cache[root.String()] = entry
	}
	count, size := 0, 0
	limitReported := false
	missingReported := false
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
		if opts.StylesheetExcluded != nil && opts.StylesheetExcluded(u.String()) {
			_ = vm.Set("__excludedStylesheetModule", u.String())
			panic(vm.NewGoError(ErrStylesheetExcluded))
		}
		if mod := cache[u.String()]; mod != nil {
			return mod.Get("exports")
		}
		body, ok := opts.Modules[u.String()]
		// Cached modules were admitted by the caller's download scope and budget.
		// ESM dependencies may use a different HTTP origin from the document.
		if !ok || (u.Scheme != "http" && u.Scheme != "https") {
			if !missingReported && opts.OnRuntimeDiagnostic != nil {
				missingReported = true
				opts.OnRuntimeDiagnostic("module_fallback_missing", fmt.Sprintf("parent=%s module=%s cached=%t", parent, u.String(), ok))
			}
			if !ok && u.Scheme == root.Scheme && u.Host == root.Host && opts.OnDependency != nil {
				opts.OnDependency(u.String())
			}
			if opts.OnDependencyFrom != nil && !ok && u.Scheme == root.Scheme && u.Host == root.Host {
				opts.OnDependencyFrom(parent, u.String())
			}
			// Interrupts cannot be caught by target JS and used as fabricated fallback values.
			vm.Interrupt(ErrDependencyPending)
			return goja.Undefined()
		}
		count++
		size += len(body)
		if count > opts.MaxDependencyModules || size > opts.MaxDependencyBytes {
			if opts.OnRuntimeDiagnostic != nil && !limitReported {
				opts.OnRuntimeDiagnostic("module_fallback_limit", fmt.Sprintf("parent=%s module=%s count=%d bytes=%d", parent, u.String(), count, size))
			}
			if opts.OnLimit != nil && !limitReported {
				opts.OnLimit("module_dependency_limit")
			}
			limitReported = true
			vm.Interrupt(ErrModuleDependencyLimit)
			return goja.Undefined()
		}
		cjs, e := esmToCJSWithURL(body, u.String())
		if e != nil {
			panic(vm.NewGoError(e))
		}
		mod := vm.NewObject()
		_ = mod.Set("exports", vm.NewObject())
		cache[u.String()] = mod
		require := vm.ToValue(func(call goja.FunctionCall) goja.Value { return resolve(u.String(), call.Argument(0).String()) })
		importer, e := makeImport(goja.Undefined(), require, vm.ToValue(u.String()))
		if e != nil {
			panic(e)
		}
		if e = runCommonJSModule(vm, u.String(), cjs, goja.Undefined(), mod, require, importer); e != nil {
			panic(e)
		}
		return mod.Get("exports")
	}
	if err := vm.Set("__require", func(call goja.FunctionCall) goja.Value { return resolve(root.String(), call.Argument(0).String()) }); err != nil {
		return err
	}
	importer, err := makeImport(goja.Undefined(), vm.Get("__require"), vm.ToValue(root.String()))
	if err != nil {
		return err
	}
	return vm.Set("__import", importer)
}

// runCommonJSModule exposes the CommonJS exports binding as a scoped global
// while the transformed module runs. Keeping it out of the wrapper parameters
// avoids colliding with legal ESM declarations such as `const exports = ...`.
// Nested module execution restores the caller's binding before it resumes.
func runCommonJSModule(vm *goja.Runtime, sourceURL string, cjs []byte, this goja.Value, module *goja.Object, require, importer goja.Value) error {
	previousExports := vm.Get("exports")
	if err := vm.Set("exports", module.Get("exports")); err != nil {
		return err
	}
	defer func() { _ = vm.Set("exports", previousExports) }()

	value, err := vm.RunScript(sourceURL, "(function(module,require,__import){"+string(cjs)+"\n})")
	if err != nil {
		return err
	}
	fn, ok := goja.AssertFunction(value)
	if !ok {
		return fmt.Errorf("transformed module wrapper is not callable")
	}
	_, err = fn(this, module, require, importer)
	return err
}
