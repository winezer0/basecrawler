package routeexec

import (
	"strings"

	"github.com/dop251/goja"
)

// Console/reportError diagnostics remain observations: an application may log
// an error and recover. They must not silently count as hydration acceptance.
func installRuntimeDiagnostics(vm *goja.Runtime, opts ExecOptions) {
	_ = vm.Set("__reportTaskLimit", func() {
		if opts.OnLimit != nil {
			opts.OnLimit("execution_task_limit")
		}
	})
	if opts.OnRuntimeState != nil {
		_ = vm.Set("__captureTimerOrigins", true)
	}
	if opts.OnEnvironmentGap != nil {
		_ = vm.Set("__reportEnvironmentGap", opts.OnEnvironmentGap)
	}
	if opts.OnRuntimeDiagnostic != nil {
		probeEvents := 0
		_ = vm.Set("__reportRuntimeProbe", func(message string) {
			if probeEvents < 256 && len(message) <= 8192 {
				probeEvents++
				opts.OnRuntimeDiagnostic("runtime_probe", message)
			}
		})
		geometryEvents := 0
		resizeEvents := 0
		_ = vm.Set("__reportResizeEvent", func(message string) {
			if resizeEvents < 64 && len(message) <= 8192 {
				resizeEvents++
				opts.OnRuntimeDiagnostic("resize_observation", message)
			}
		})
		_ = vm.Set("__reportGeometryEvent", func(message string) {
			if geometryEvents < 64 && len(message) <= 8192 {
				geometryEvents++
				opts.OnRuntimeDiagnostic("geometry_observation", message)
			}
		})
		seen := map[string]bool{}
		_ = vm.Set("__reportLayoutBlocker", func(message string) {
			if len(seen) < 16 && len(message) <= 65536 && !seen[message] {
				seen[message] = true
				opts.OnRuntimeDiagnostic("layout_dependency", message)
			}
		})
	}
	failures := []map[string]any{}
	failureSeen := map[string]bool{}
	_ = vm.Set("__executionReportedFailures", func() []map[string]any { return failures })
	_ = vm.Set("__executionReportedFatalReason", func() string {
		for _, failure := range failures {
			if !failure["geometry_pending"].(bool) {
				return failure["message"].(string)
			}
		}
		return ""
	})
	reported := ""
	reportedGeometry := false
	_ = vm.Set("__executionReportedReason", func() string { return reported })
	_ = vm.Set("__executionReportedGeometry", func() bool { return reportedGeometry })
	count := 0
	report := func(kind string, args []goja.Value) {
		if count >= 128 {
			return
		}
		count++
		parts := []string{}
		for _, value := range args {
			if len(parts) >= 8 {
				break
			}
			text := value.String()
			if object, ok := value.(*goja.Object); ok {
				if stack := object.Get("stack"); stack != nil && !goja.IsUndefined(stack) && !goja.IsNull(stack) {
					// Frameworks can clear stack while retaining the actual error.
					if stackText := stack.String(); strings.TrimSpace(stackText) != "" {
						text = stackText
					}
				}
			}
			if len(text) > 2048 {
				text = text[:2048]
			}
			parts = append(parts, text)
		}
		message := strings.Join(parts, " ")
		if kind == "reportError" && message != "" {
			geometry := false
			for _, value := range args {
				geometry = geometry || isGeometryValue(value)
			}
			key := message
			if geometry {
				key = "geometry:" + key
			}
			if !failureSeen[key] && len(failures) < 32 {
				failureSeen[key] = true
				failures = append(failures, map[string]any{"kind": "reported_error", "message": message, "geometry_pending": geometry})
			}
		}
		if kind == "reportError" && reported == "" {
			reported = message
			for _, value := range args {
				if isGeometryValue(value) {
					reportedGeometry = true
				}
			}
		}
		if opts.OnRuntimeDiagnostic != nil {
			opts.OnRuntimeDiagnostic(kind, message)
		}
	}
	console := vm.Get("console").ToObject(vm)
	for _, kind := range []string{"error", "warn"} {
		_ = console.Set(kind, func(call goja.FunctionCall) goja.Value {
			report("console."+kind, call.Arguments)
			return goja.Undefined()
		})
	}
	_ = vm.Set("reportError", func(call goja.FunctionCall) goja.Value {
		report("reportError", call.Arguments)
		return goja.Undefined()
	})
}

// Called after the loader's RunString returns and Goja drains its microtasks.
// Pending timer work is evidence of incomplete execution, not an empty success.
func reportRuntimeState(vm *goja.Runtime, opts ExecOptions) {
	reportExecutionFailures(vm, opts)
	if opts.OnRuntimeState == nil {
		return
	}
	state := map[string]int64{}
	for key, expression := range map[string]string{
		"entries":                      "typeof __turboEntryCount==='number'?__turboEntryCount:0",
		"modules":                      "typeof __turboInstantiated==='number'?__turboInstantiated:0",
		"pending_timers":               "typeof __timerQueue!=='undefined'?__timerQueue.length:0",
		"pending_stream_reads":         "typeof __streamPendingReads==='number'?__streamPendingReads:0",
		"pending_fetch_reads":          "typeof __pendingFetchReads==='number'?__pendingFetchReads:0",
		"cancelled_fetch_calls":        "typeof __capturedRequests!=='undefined'?__capturedRequests.filter(r=>r.Cancelled).length:0",
		"dom_nodes":                    "typeof __domNodeCount==='number'?__domNodeCount:0",
		"dom_event_listeners":          "typeof __domListenerCount==='function'?__domListenerCount():0",
		"task_callbacks":               "typeof __timerCallbacks==='number'?__timerCallbacks:0",
		"task_limit_reached":           "typeof __timerStopReason!=='undefined'&&__timerStopReason==='task_limit'?1:0",
		"media_query_objects":          "typeof __mediaQueryCount==='number'?__mediaQueryCount:0",
		"intersection_targets":         "typeof __intersectionRegistrations==='number'?__intersectionRegistrations:0",
		"resize_targets":               "typeof __resizeRegistrations==='number'?__resizeRegistrations:0",
		"pending_resize_targets":       "typeof __resizePending==='function'?__resizePending():0",
		"pending_intersection_targets": "typeof __intersectionPending==='function'?__intersectionPending():0",
		"virtual_scroll_steps":         "typeof __virtualScrollSteps==='number'?__virtualScrollSteps:0",
	} {
		if value, err := vm.RunString(expression); err == nil {
			state[key] = value.ToInteger()
		}
	}
	opts.OnRuntimeState(state)
	if state["pending_timers"] > 0 && opts.OnRuntimeDiagnostic != nil {
		value, err := vm.RunString(`JSON.stringify(__timerQueue.slice(0,8).map(t=>({id:t.id,at:t.at,repeat:t.repeat,origin:t.origin||""})))`)
		if err == nil {
			opts.OnRuntimeDiagnostic("pending_tasks", value.String())
		}
	}
}
