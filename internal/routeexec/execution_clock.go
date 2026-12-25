package routeexec

import (
	"time"

	"github.com/dop251/goja"
)

func installExecutionClock(vm *goja.Runtime, opts ExecOptions) {
	opts = opts.withDefaults()
	_ = vm.Set("__timerWindowMS", float64(opts.VirtualTimeWindow)/float64(time.Millisecond))
	_ = vm.Set("__timerMaxMS", float64(opts.MaxVirtualTime)/float64(time.Millisecond))
	_ = vm.Set("__timerProgressClock", -1)
	origin := opts.TimeOrigin
	if origin.IsZero() {
		origin = time.Now()
	}
	now := func() time.Time {
		clock := vm.Get("__timerClock")
		if clock == nil {
			return origin
		}
		ms := clock.ToInteger()
		if ms < 0 || ms > int64((1<<63-1)/int64(time.Millisecond)) {
			return origin
		}
		return origin.Add(time.Duration(ms) * time.Millisecond)
	}
	vm.SetTimeSource(now)
	_ = vm.Set("__executionNowMS", func() int64 { return now().UnixMilli() })
}
