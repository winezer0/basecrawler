package routeexec

import (
	"errors"
	"fmt"

	"github.com/dop251/goja"
)

var ErrTaskLimit = errors.New("execution task limit reached")

// ErrRecurringTasks means future recurring callbacks were retained but deferred.
// It does not assert that later iterations cannot discover additional URLs.
var ErrRecurringTasks = errors.New("recurring timer tasks deferred")

// Each VM entry runs at most one timer. Returning to Go gives Goja a microtask
// checkpoint before choosing the next timer, including timers created by jobs.
// The existing VM interrupt/deadline bounds callbacks and infinite microtasks.
func drainExecutionTasks(vm *goja.Runtime) error {
	for {
		if reason := vm.Get("__timerStopReason"); reason != nil && reason.String() == "task_limit" {
			return ErrTaskLimit
		}
		// reportError notifies the host; it does not cancel independent tasks.
		// Keep it in the final result while actual task throws/rejections stop.
		if err := executionAsyncErrorWithReported(vm, false); err != nil && !errors.Is(err, ErrExecutionPending) {
			_ = vm.Set("__timerStopReason", "execution_error")
			return err
		}
		runnable, err := vm.RunString(`__runnableTimers()`)
		if err != nil {
			return err
		}
		queue := runnable.ToObject(vm)
		// Give already bound controls an input turn before advancing virtual
		// time. A self-rescheduling background poll must not starve clicks.
		if queue.Get("length").ToInteger() > 0 {
			future, err := vm.RunString(`__runnableTimers().every(t=>t.at>__timerClock)`)
			if err != nil {
				return err
			}
			if future.ToBoolean() {
				if advance, ok := goja.AssertFunction(vm.Get("__interactionAdvance")); ok {
					value, err := advance(goja.Undefined(), vm.ToValue(true))
					if err != nil {
						return err
					}
					if value.ToBoolean() {
						continue
					}
				}
			}
		}
		if queue.Get("length").ToInteger() == 0 {
			if advance, ok := goja.AssertFunction(vm.Get("__intersectionAdvance")); ok {
				value, err := advance(goja.Undefined())
				if err != nil {
					return err
				}
				if value.ToBoolean() {
					continue
				}
			}
			if advance, ok := goja.AssertFunction(vm.Get("__interactionAdvance")); ok {
				value, err := advance(goja.Undefined())
				if err != nil {
					if environmentErr := executionEnvironmentError(vm); environmentErr != nil {
						return fmt.Errorf("%w: %v", environmentErr, err)
					}
					return err
				}
				if value.ToBoolean() {
					continue
				}
			}
			var recurring error
			if vm.Get("__timerQueue").ToObject(vm).Get("length").ToInteger() > 0 {
				recurring = ErrRecurringTasks
			}
			if err := executionAsyncError(vm); err != nil {
				_ = vm.Set("__timerStopReason", "waiting_input")
				return errors.Join(err, recurring)
			}
			if recurring != nil {
				_ = vm.Set("__timerStopReason", "recurring_deferred")
				return recurring
			}
			_ = vm.Set("__timerStopReason", "completed")
			return nil
		}
		if _, err := vm.RunString(`__runNextTimer();`); err != nil {
			if vm.Get("__timerStopReason").String() == "task_limit" {
				return fmt.Errorf("%w: %v", ErrTaskLimit, err)
			}
			_ = vm.Set("__timerStopReason", "execution_error")
			return fmt.Errorf("execute timer task: %w", err)
		}
	}
}
