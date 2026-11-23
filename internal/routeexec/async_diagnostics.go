package routeexec

import (
	"errors"
	"fmt"

	"github.com/dop251/goja"
)

var ErrExecutionPending = errors.New("execution has pending stream reads")
var ErrReportedRuntime = errors.New("execution reported an uncaught runtime error")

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
}

func executionAsyncError(vm *goja.Runtime) error {
	if err := executionEnvironmentError(vm); err != nil {
		return err
	}
	if err := executionPromiseError(vm); err != nil {
		return err
	}
	if fn, ok := goja.AssertFunction(vm.Get("__intersectionPending")); ok {
		value, err := fn(goja.Undefined())
		if err != nil {
			return err
		}
		if value.ToInteger() > 0 {
			return fmt.Errorf("%w: %d intersection targets require layout", ErrExecutionPending, value.ToInteger())
		}
	}
	return nil
}

func executionEnvironmentError(vm *goja.Runtime) error {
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

func executionPromiseError(vm *goja.Runtime) error {
	if fn, ok := goja.AssertFunction(vm.Get("__executionReportedReason")); ok {
		value, err := fn(goja.Undefined())
		if err != nil {
			return err
		}
		if value.String() != "" {
			return fmt.Errorf("%w: %s", ErrReportedRuntime, value.String())
		}
	}
	fn, ok := goja.AssertFunction(vm.Get("__executionUnhandledReason"))
	if ok {
		value, err := fn(goja.Undefined())
		if err != nil {
			return err
		}
		if reason := value.String(); reason != "" {
			return fmt.Errorf("unhandled execution promise rejection: %s", reason)
		}
	}
	if value := vm.Get("__streamPendingReads"); value != nil && value.ToInteger() > 0 {
		return fmt.Errorf("%w: %d", ErrExecutionPending, value.ToInteger())
	}
	return nil
}
