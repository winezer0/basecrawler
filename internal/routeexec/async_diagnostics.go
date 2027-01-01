package routeexec

import (
	"errors"
	"fmt"

	"github.com/dop251/goja"
)

// ErrModuleDependencyLimit means a known module could not be evaluated within its dependency budget.
var ErrModuleDependencyLimit = errors.New("execution module dependency budget exceeded")

var ErrExecutionPending = errors.New("execution has pending runtime input")
var ErrResponsePending = errors.Join(ErrDependencyPending, ErrExecutionPending)
var ErrReportedRuntime = errors.New("execution reported an uncaught runtime error")

// ErrStylesheetExcluded retains execution uncertainty caused by CSS exclusion.
var ErrStylesheetExcluded = errors.New("execution requires stylesheet semantics excluded by policy")

// Goja drains microtasks, but unhandled promise rejections otherwise do not
// become RunString errors. Keep failures distinct from a successful empty run.
func installPromiseDiagnostics(vm *goja.Runtime) {
	pending := map[*goja.Promise]bool{}
	var order []*goja.Promise
	overflow := false
	vm.SetPromiseRejectionTracker(func(promise *goja.Promise, operation goja.PromiseRejectionOperation) {
		if operation == goja.PromiseRejectionReject {
			if len(order) >= 4096 {
				overflow = true
				return
			}
			pending[promise] = true
			order = append(order, promise)
		} else {
			delete(pending, promise)
		}
	})
	_ = vm.Set("__executionUnhandledFailures", func() []map[string]any {
		failures := []map[string]any{}
		seen := map[string]bool{}
		for _, promise := range order {
			if !pending[promise] {
				continue
			}
			reason := promise.Result().String()
			if object, ok := promise.Result().(*goja.Object); ok {
				if stack := object.Get("stack"); stack != nil && !goja.IsUndefined(stack) && !goja.IsNull(stack) {
					reason = stack.String()
				}
			}
			if len(reason) > 2048 {
				reason = reason[:2048]
			}
			geometry := isGeometryValue(promise.Result())
			key := reason
			if geometry {
				key = "geometry:" + key
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			failures = append(failures, map[string]any{"kind": "unhandled_rejection", "message": reason, "geometry_pending": geometry})
			if len(failures) >= 32 {
				break
			}
		}
		return failures
	})
	_ = vm.Set("__executionUnhandledFatalReason", func() string {
		for _, promise := range order {
			if pending[promise] && !isGeometryValue(promise.Result()) {
				reason := promise.Result().String()
				if object, ok := promise.Result().(*goja.Object); ok {
					if stack := object.Get("stack"); stack != nil && !goja.IsUndefined(stack) && !goja.IsNull(stack) {
						reason = stack.String()
					}
				}
				if len(reason) > 2048 {
					reason = reason[:2048]
				}
				return reason
			}
		}
		return ""
	})

	_ = vm.Set("__executionUnhandledReason", func() string {
		if overflow {
			return "promise diagnostics execution limit"
		}
		for _, promise := range order {
			if pending[promise] {
				value := promise.Result()
				reason := value.String()
				if object, ok := value.(*goja.Object); ok {
					if stack := object.Get("stack"); stack != nil && !goja.IsUndefined(stack) && !goja.IsNull(stack) {
						reason = stack.String()
					}
				}
				if len(reason) > 2048 {
					reason = reason[:2048]
				}
				return reason
			}
		}
		return ""
	})
	_ = vm.Set("__executionUnhandledGeometry", func() bool {
		if overflow {
			return false
		}
		for _, promise := range order {
			if pending[promise] {
				return isGeometryValue(promise.Result())
			}
		}
		return false
	})
}

func isGeometryValue(value goja.Value) bool {
	if object, ok := value.(*goja.Object); ok {
		flag := object.Get("__basecrawlerGeometry")
		return flag != nil && flag.ToBoolean()
	}
	return false
}

// A private symbol carries host provenance without changing JS TypeError semantics.
var stylesheetExceptionCause = goja.NewSymbol("excluded stylesheet cause")

func excludedStylesheetException(vm *goja.Runtime, source string) *goja.Object {
	object := vm.NewTypeError("stylesheet excluded by policy: " + source)
	_ = object.SetSymbol(stylesheetExceptionCause, vm.ToValue(fmt.Errorf("%w: %s", ErrStylesheetExcluded, source)))
	return object
}

func normalizeExecutionException(err error) error {
	var exception *goja.Exception
	if errors.As(err, &exception) {
		if object, ok := exception.Value().(*goja.Object); ok {
			if value := object.GetSymbol(stylesheetExceptionCause); value != nil {
				if cause, ok := value.Export().(error); ok && errors.Is(cause, ErrStylesheetExcluded) {
					return fmt.Errorf("%w: %v", cause, err)
				}
			}
		}
	}
	if errors.As(err, &exception) && isGeometryValue(exception.Value()) {
		return fmt.Errorf("%w: %v", ErrExecutionPending, err)
	}
	return err
}

func geometryDiagnosticFlag(vm *goja.Runtime, name string) bool {
	if fn, ok := goja.AssertFunction(vm.Get(name)); ok {
		value, err := fn(goja.Undefined())
		return err == nil && value.ToBoolean()
	}
	return false
}

func executionAsyncError(vm *goja.Runtime) error {
	return executionAsyncErrorWithReported(vm, true)
}

func executionAsyncErrorWithReported(vm *goja.Runtime, includeReported bool) error {
	if err := executionEnvironmentError(vm); err != nil {
		return err
	}
	var pending []error
	if includeReported {
		if fn, ok := goja.AssertFunction(vm.Get("__styleInteractionDeferred")); ok {
			value, err := fn(goja.Undefined())
			if err != nil {
				return err
			}
			if value.ToBoolean() {
				pending = append(pending, stylesheetExcludedError(vm))
			}
		}
	}
	if err := executionPromiseError(vm, includeReported); err != nil {
		if !errors.Is(err, ErrExecutionPending) {
			return err
		}
		pending = append(pending, err)
	}
	if fn, ok := goja.AssertFunction(vm.Get("__intersectionPending")); ok {
		value, err := fn(goja.Undefined())
		if err != nil {
			return err
		}
		if value.ToInteger() > 0 {
			pending = append(pending, fmt.Errorf("%w: %d intersection targets require layout", ErrExecutionPending, value.ToInteger()))
		}
	}
	if value := vm.Get("__pendingFetchReads"); value != nil && value.ToInteger() > 0 {
		pending = append(pending, fmt.Errorf("%w: %d fetch responses unavailable", ErrResponsePending, value.ToInteger()))
	}
	return errors.Join(pending...)
}

func executionEnvironmentError(vm *goja.Runtime) error {
	if fn, ok := goja.AssertFunction(vm.Get("__cookieContextPending")); ok {
		value, err := fn(goja.Undefined())
		if err != nil {
			return err
		}
		if value.ToBoolean() {
			return ErrCookieContext
		}
	}
	if module := vm.Get("__excludedStylesheetModule"); module != nil && !goja.IsUndefined(module) {
		return fmt.Errorf("%w: module %s", ErrStylesheetExcluded, module.String())
	}
	if fn, ok := goja.AssertFunction(vm.Get("__stylesheetPolicyExcluded")); ok {
		value, err := fn(goja.Undefined())
		if err != nil {
			return err
		}
		if value.ToBoolean() {
			return stylesheetExcludedError(vm)
		}
	}
	if fn, ok := goja.AssertFunction(vm.Get("__stylesheetDependencyPending")); ok {
		value, err := fn(goja.Undefined())
		if err != nil {
			return err
		}
		if value.ToBoolean() {
			return fmt.Errorf("%w: stylesheet dependency unavailable", ErrDependencyPending)
		}
	}
	if fn, ok := goja.AssertFunction(vm.Get("__mediaExecutionError")); ok {
		value, err := fn(goja.Undefined())
		if err != nil {
			return err
		}
		if value.String() != "" {
			kind := ErrMediaUnsupported
			if needs, ok := goja.AssertFunction(vm.Get("__mediaExecutionNeedsContext")); ok {
				flag, err := needs(goja.Undefined())
				if err != nil {
					return err
				}
				if flag.ToBoolean() {
					kind = ErrMediaContext
				}
			}
			return fmt.Errorf("%w: %s", kind, value.String())
		}
	}
	return nil
}

func executionPromiseError(vm *goja.Runtime, includeReported bool) error {
	names := []string{"__executionUnhandledFatalReason"}
	if includeReported {
		names = append([]string{"__executionReportedFatalReason"}, names...)
	}
	for _, name := range names {
		if fn, ok := goja.AssertFunction(vm.Get(name)); ok {
			value, err := fn(goja.Undefined())
			if err != nil {
				return err
			}
			if value.String() != "" {
				return fmt.Errorf("%w: %s", ErrReportedRuntime, value.String())
			}
		}
	}

	geometryPending := ""
	if fn, ok := goja.AssertFunction(vm.Get("__executionReportedReason")); ok && includeReported {
		value, err := fn(goja.Undefined())
		if err != nil {
			return err
		}
		if value.String() != "" {
			if geometryDiagnosticFlag(vm, "__executionReportedGeometry") {
				geometryPending = value.String()
			} else {
				return fmt.Errorf("%w: %s", ErrReportedRuntime, value.String())
			}
		}
	}
	fn, ok := goja.AssertFunction(vm.Get("__executionUnhandledReason"))
	if ok {
		value, err := fn(goja.Undefined())
		if err != nil {
			return err
		}
		if reason := value.String(); reason != "" {
			if geometryDiagnosticFlag(vm, "__executionUnhandledGeometry") {
				geometryPending = reason
			} else {
				return fmt.Errorf("unhandled execution promise rejection: %s", reason)
			}
		}
	}
	if geometryPending != "" {
		return fmt.Errorf("%w: %s", ErrExecutionPending, geometryPending)
	}
	if value := vm.Get("__streamPendingReads"); value != nil && value.ToInteger() > 0 {
		return fmt.Errorf("%w: %d", ErrExecutionPending, value.ToInteger())
	}
	return nil
}

// stylesheetExcludedError retains the first observed dependency across deferred interactions.
func stylesheetExcludedError(vm *goja.Runtime) error {
	if fn, ok := goja.AssertFunction(vm.Get("__excludedStylesheetSource")); ok {
		value, err := fn(goja.Undefined())
		if err == nil && value.String() != "" {
			source := value.String()
			if len(source) > 2048 {
				source = source[:2048]
			}
			return fmt.Errorf("%w: %s", ErrStylesheetExcluded, source)
		}
	}
	return ErrStylesheetExcluded
}

// Keep the interrupted VM stack without calling back into the stopped runtime.
func reportExecutionTimeout(opts ExecOptions, stage string, err error) {
	if opts.OnRuntimeDiagnostic == nil {
		return
	}
	message := stage
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		message += ": " + interrupted.String()
	} else if err != nil {
		message += ": " + err.Error()
	}
	if len(message) > 4096 {
		message = message[:4096]
	}
	opts.OnRuntimeDiagnostic("execution_timeout", message)
}
