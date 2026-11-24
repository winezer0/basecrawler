package routeexec

import (
	"time"

	"github.com/dop251/goja"
)

func installExecutionClock(vm *goja.Runtime, opts ExecOptions) {
	origin := opts.TimeOrigin
	if origin.IsZero() {
		origin = time.Now()
	}
	vm.SetTimeSource(func() time.Time {
		clock := vm.Get("__timerClock")
		if clock == nil {
			return origin
		}
		ms := clock.ToInteger()
		if ms < 0 || ms > int64((1<<63-1)/int64(time.Millisecond)) {
			return origin
		}
		return origin.Add(time.Duration(ms) * time.Millisecond)
	})
}
