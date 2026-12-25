package routeexec

import (
	"fmt"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"
)

const executionJSTarget = api.ES2017

// compileClassicScript lowers only compiler-rejected, unsupported syntax.
// FormatDefault preserves classic global bindings; no CommonJS wrapper is added.
// The caller's existing source and end-to-end execution budgets remain in force.
func compileClassicScript(name string, src []byte, opts ExecOptions, deadline time.Time) (*goja.Program, error) {
	if len(src) > opts.MaxSourceBytes {
		return nil, ErrSourceLimit
	}
	if execRemaining(deadline) <= 0 {
		return nil, execTimeoutErr(opts)
	}
	key := compileCacheKey(name, src, opts.MaxSourceBytes)
	if p := opts.CompileCache.get(key); p != nil {
		return p, nil
	}
	program, err := goja.Compile(name, string(rewriteDynamicImport(src)), false)
	if err == nil {
		opts.CompileCache.put(key, program, len(src)+len(name))
		return program, nil
	}
	if !strings.Contains(err.Error(), "not supported yet") {
		return program, err
	}
	if execRemaining(deadline) <= 0 {
		return nil, execTimeoutErr(opts)
	}
	result := api.Transform(string(src), api.TransformOptions{
		Loader: api.LoaderJS, Format: api.FormatDefault, Platform: api.PlatformBrowser,
		Target: executionJSTarget, Sourcefile: name,
		MinifyWhitespace: true,
	})
	if len(result.Errors) > 0 {
		return nil, fmt.Errorf("lower classic syntax: %s", result.Errors[0].Text)
	}
	if len(result.Code) > opts.MaxSourceBytes {
		return nil, ErrSourceLimit
	}
	if execRemaining(deadline) <= 0 {
		return nil, execTimeoutErr(opts)
	}
	program, err = goja.Compile(name, string(rewriteDynamicImport(result.Code)), false)
	if execRemaining(deadline) <= 0 {
		return nil, execTimeoutErr(opts)
	}
	if err == nil {
		opts.CompileCache.put(key, program, len(src)+len(name))
	}
	return program, err
}
