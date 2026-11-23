package routeexec

import (
	"encoding/json"

	"github.com/dop251/goja"
)

// Capture independent observed failures without claiming to execute branches
// that were never reached. Handled promise rejections are excluded at snapshot.
func reportExecutionFailures(vm *goja.Runtime, opts ExecOptions) {
	if opts.OnRuntimeDiagnostic == nil {
		return
	}
	failures := map[string]any{}
	for _, kind := range []string{"reported", "unhandled"} {
		name := "__executionReportedFailures"
		if kind == "unhandled" {
			name = "__executionUnhandledFailures"
		}
		if fn, ok := goja.AssertFunction(vm.Get(name)); ok {
			value, err := fn(goja.Undefined())
			if err == nil && !goja.IsUndefined(value) && !goja.IsNull(value) && value.ToObject(vm).Get("length") != nil && value.ToObject(vm).Get("length").ToInteger() > 0 {
				failures[kind] = value.Export()
			}
		}
	}
	if len(failures) == 0 {
		return
	}
	encoded, err := json.Marshal(failures)
	if err == nil {
		opts.OnRuntimeDiagnostic("runtime_failures", string(encoded))
	}
}
