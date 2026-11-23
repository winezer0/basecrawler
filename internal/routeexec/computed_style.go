package routeexec

import (
	"encoding/json"
	"fmt"

	"github.com/dop251/goja"
	"github.com/winezer0/basecrawler/base"
)

func installComputedStyle(vm *goja.Runtime, opts ExecOptions) error {
	environment := base.DefaultMediaEnvironment()
	if opts.MediaEnvironment != nil {
		environment = *opts.MediaEnvironment
	}
	_ = vm.Set("__styleMediaCondition", func(query string) map[string]any {
		matches, err := evaluateMediaQuery(query, environment)
		message := ""
		if err != nil {
			message = err.Error()
		}
		return map[string]any{"known": err == nil, "matches": matches, "error": message}
	})
	// Parsing stays inside the VM deadline and is bounded separately by bytes,
	// nodes, rules and CSS recursion. No generic object supplies missing values.
	parser := &styleParser{layers: map[string]int{}}
	bytes := 0
	missingDependency := false
	_ = vm.Set("__stylesheetDependencyPending", func() bool { return missingDependency })
	_ = vm.Set("__registeredStyleProperty", func(name string) bool { return parser.registered[name] })
	_ = vm.Set("__resetObservedStyles", func() { parser = &styleParser{layers: map[string]int{}}; bytes = 0 })
	_ = vm.Set("__parseObservedStyle", func(call goja.FunctionCall) goja.Value {
		body, source := call.Argument(0).String(), call.Argument(1).String()
		if source != "" {
			content, ok := opts.Stylesheets[source]
			if !ok {
				missingDependency = true
				if opts.OnStylesheetDependency != nil {
					opts.OnStylesheetDependency(source)
				}
				if opts.OnDependencyFrom != nil {
					opts.OnDependencyFrom(opts.SourceURL, source)
				}
				if opts.OnDependency != nil {
					opts.OnDependency(source)
				}
				panic(vm.NewTypeError("stylesheet dependency unavailable: " + source))
			}
			body = string(content)
		}
		bytes += len(body)
		if bytes > 4<<20 {
			panic(vm.NewTypeError("CSS input byte limit"))
		}
		body, err := stripStyleComments(body)
		if err != nil {
			panic(vm.NewTypeError(err.Error()))
		}
		parser.fontSource = source
		before := len(parser.rules)
		if err := parser.parse(body, "", nil, nil, nil, "", 0); err != nil {
			panic(vm.NewTypeError(err.Error()))
		}
		encoded, err := json.Marshal(parser.rules[before:])
		if err != nil {
			panic(vm.NewTypeError(err.Error()))
		}
		return vm.ToValue(string(encoded))
	})
	_ = vm.Set("__parseInlineStyle", func(text string) string {
		if len(text) > 65536 {
			panic(vm.NewTypeError("inline CSS byte limit"))
		}
		clean, err := stripStyleComments(text)
		if err != nil {
			panic(vm.NewTypeError(err.Error()))
		}
		declarations, err := styleDeclarations(clean)
		if err != nil {
			panic(vm.NewTypeError(err.Error()))
		}
		encoded, _ := json.Marshal(declarations)
		return string(encoded)
	})
	if err := installFontMetrics(vm, opts, func() []observedFontFace { return parser.fontFaces }); err != nil {
		return err
	}
	_, err := vm.RunScript("basecrawler:computed-style", styleSelectorsSrc+computedStyleSrc)
	if err != nil {
		return fmt.Errorf("install computed style: %w", err)
	}
	return nil
}
