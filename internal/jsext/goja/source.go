package goja

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"github.com/evanw/esbuild/pkg/api"
)

// AnalysisError reports incomplete static evidence without discarding peer results.
type AnalysisError struct {
	Kind      string
	Err       error
	Damaged   []string
	Recovered bool
}

func (e *AnalysisError) Error() string {
	return fmt.Sprintf("JavaScript analysis %s: %v", e.Kind, e.Err)
}
func (e *AnalysisError) Unwrap() error { return e.Err }

var ErrAnalysisIncomplete = errors.New("JavaScript analysis incomplete")

func (e *AnalysisError) Is(target error) bool { return target == ErrAnalysisIncomplete }

const maxLoweredSourceBytes = 4 << 20

func parseStaticSource(src []byte) (*ast.Program, []byte, bool, error) {

	prefix := bytes.TrimSpace(src)
	if len(prefix) > 32 {
		prefix = prefix[:32]
	}
	trimmed := strings.ToLower(string(prefix))
	if strings.HasPrefix(trimmed, "<template") || strings.HasPrefix(trimmed, "<html") || strings.HasPrefix(trimmed, "<!doctype") {
		return nil, src, false, &AnalysisError{Kind: "unsupported_container", Err: fmt.Errorf("HTML container requires HTML extraction")}
	}
	program, originalErr := parser.ParseFile(nil, "", src, 0)
	if originalErr == nil {
		return program, src, false, nil
	}
	result := api.Transform(string(src), api.TransformOptions{Loader: api.LoaderJSX, Format: api.FormatCommonJS, Platform: api.PlatformBrowser, Target: api.ES2017, MinifyWhitespace: true, TreeShaking: api.TreeShakingFalse, LegalComments: api.LegalCommentsInline, Supported: map[string]bool{"dynamic-import": false}})
	if len(result.Errors) == 0 {
		limit := loweredSourceLimit(len(src))
		if len(result.Code) > limit {
			return nil, src, false, &AnalysisError{Kind: "source_limit", Err: fmt.Errorf("lowered source exceeds %d bytes", limit)}
		}
		lowered, err := parser.ParseFile(nil, "", result.Code, 0)
		if err == nil {
			return lowered, result.Code, true, nil
		}
	}
	if code := lowerAsyncModule(src); len(code) > 0 && len(code) <= loweredSourceLimit(len(src)) {
		if f, err := parser.ParseFile(nil, "", code, 0); err == nil {
			return f, code, true, nil
		}
	}
	if recovered, prepared, damaged := recoverStatements(src); recovered != nil {
		return recovered, prepared, false, &AnalysisError{Kind: "incomplete", Err: originalErr, Damaged: damaged, Recovered: true}
	}
	if program != nil {
		return program, src, false, &AnalysisError{Kind: "incomplete", Err: originalErr}
	}
	return nil, src, false, &AnalysisError{Kind: "incomplete", Err: originalErr}
}

func loweredSourceLimit(sourceBytes int) int {
	if sourceBytes > 16<<20 {
		return 64 << 20
	}
	limit := sourceBytes * 4
	if limit < maxLoweredSourceBytes {
		limit = maxLoweredSourceBytes
	}
	return limit
}
