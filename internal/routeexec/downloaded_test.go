package routeexec

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestDownloadedRuntimeFixture(t *testing.T) {
	path := os.Getenv("ROUTE_EXEC_FIXTURE")
	if path == "" {
		t.Skip("optional downloaded fixture")
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if dst := os.Getenv("ROUTE_EXEC_DEBUG_OUT"); dst != "" {
		if cjs, e := esmToCJS(src); e == nil {
			if e = os.WriteFile(dst, cjs, 0600); e != nil {
				t.Fatal(e)
			}
		}
	}
	opts := ExecOptions{SourceURL: os.Getenv("ROUTE_EXEC_SOURCE_URL"), DocumentURL: os.Getenv("ROUTE_EXEC_DOCUMENT_URL")}
	if path := os.Getenv("ROUTE_EXEC_DOCUMENT_HTML"); path != "" {
		opts.DocumentHTML, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range map[string]*int{"ROUTE_EXEC_MAX_DEPENDENCIES": &opts.MaxDependencyModules, "ROUTE_EXEC_MAX_DEPENDENCY_BYTES": &opts.MaxDependencyBytes} {
		if value := os.Getenv(name); value != "" {
			n, e := strconv.Atoi(value)
			if e != nil || n <= 0 {
				t.Fatalf("invalid %s", name)
			}
			*target = n
		}
	}
	if manifest := os.Getenv("ROUTE_EXEC_MODULE_MANIFEST"); manifest != "" {
		data, e := os.ReadFile(manifest)
		if e != nil {
			t.Fatal(e)
		}
		var files map[string]string
		if e := json.Unmarshal(data, &files); e != nil {
			t.Fatal(e)
		}
		opts.Modules = map[string][]byte{}
		for url, path := range files {
			body, e := os.ReadFile(path)
			if e != nil {
				t.Fatal(e)
			}
			opts.Modules[url] = body
		}
	}
	dependencies := []map[string]string{}
	limits := []string{}
	gaps := []map[string]string{}
	diagnostics := []map[string]string{}
	pendingTasks := "[]"
	state := map[string]int64{}
	var diagnosticMu sync.Mutex
	opts.OnRuntimeDiagnostic = func(kind, message string) {
		diagnosticMu.Lock()
		defer diagnosticMu.Unlock()
		if kind == "pending_tasks" {
			pendingTasks = message
			return
		}
		diagnostics = append(diagnostics, map[string]string{"kind": kind, "message": message})
	}
	opts.OnRuntimeState = func(value map[string]int64) { diagnosticMu.Lock(); defer diagnosticMu.Unlock(); state = value }
	opts.OnEnvironmentGap = func(operation, stack string) {
		diagnosticMu.Lock()
		defer diagnosticMu.Unlock()
		gaps = append(gaps, map[string]string{"operation": operation, "stack": stack})
	}
	opts.OnDependencyFrom = func(parent, dependency string) {
		diagnosticMu.Lock()
		defer diagnosticMu.Unlock()
		dependencies = append(dependencies, map[string]string{"parent": parent, "url": dependency})
	}
	opts.OnLimit = func(reason string) { diagnosticMu.Lock(); defer diagnosticMu.Unlock(); limits = append(limits, reason) }
	start := time.Now()
	got, err := ExtractByExec(src, opts)
	diagnosticMu.Lock()
	defer diagnosticMu.Unlock()
	status := "initialized_no_requests"
	switch {
	case errors.Is(err, ErrDependencyPending):
		status = "blocked_dependency"
	case errors.Is(err, ErrExecutionPending):
		status = "blocked_input"
	case errors.Is(err, ErrSkipExec):
		status = "unsupported_entry"
	case errors.Is(err, ErrTimeLimit), errors.Is(err, ErrSourceLimit), len(limits) > 0:
		status = "execution_limit"
	case err != nil:
		status = "execution_error"
	case len(got.Requests) > 0:
		status = "captured_requests"
	case len(diagnostics) > 0:
		status = "runtime_diagnostics"
	case state["pending_timers"] > 0:
		status = "pending_tasks"
	case len(gaps) > 0:
		status = "initialized_with_environment_gaps"
	}
	if dst := os.Getenv("ROUTE_EXEC_REPORT"); dst != "" {
		message := ""
		if err != nil {
			message = err.Error()
		}
		data, e := json.MarshalIndent(map[string]any{"status": status, "error": message, "elapsed_seconds": time.Since(start).Seconds(), "dependencies": dependencies, "limits": limits, "environment_gaps": gaps, "runtime_diagnostics": diagnostics, "runtime_state": state, "pending_tasks": json.RawMessage(pendingTasks), "requests": got.Requests, "chunks": got.Chunks, "routes": got.Routes, "network_requests": 0, "coverage_accepted": false}, "", "  ")
		if e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(dst, data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	t.Logf("routes=%d chunks=%d requests=%d", len(got.Routes), len(got.Chunks), len(got.Requests))
	if err != nil {
		t.Fatal(err)
	}
}
