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
	parsers := map[int64]*styleParser{}
	bytes, steps, rules := 0, 0, 0
	missingDependency := false
	excludedDependency, deferredInteraction := false, false
	excludedSource := ""
	_ = vm.Set("__excludedStylesheetSource", func() string { return excludedSource })
	_ = vm.Set("__stylesheetDependencyPending", func() bool { return missingDependency })
	_ = vm.Set("__stylesheetPolicyExcluded", func() bool { return excludedDependency })
	_ = vm.Set("__styleInteractionDeferred", func() bool { return deferredInteraction })
	_ = vm.Set("__deferExcludedStyleInteraction", func() bool {
		if !excludedDependency {
			return false
		}
		excludedDependency, deferredInteraction = false, true
		return true
	})
	_ = vm.Set("__registeredStyleProperty", func(name string, scope int64) bool {
		parser := parsers[scope]
		return parser != nil && parser.registered[name]
	})
	_ = vm.Set("__resetObservedStyles", func() {
		parsers = map[int64]*styleParser{}
		bytes, steps, rules = 0, 0, 0
	})
	_ = vm.Set("__parseObservedStyle", func(call goja.FunctionCall) goja.Value {
		body, source := call.Argument(0).String(), call.Argument(1).String()
		scope := call.Argument(2).ToInteger()
		parser := parsers[scope]
		if parser == nil {
			if len(parsers) >= 20000 {
				panic(vm.NewTypeError("CSS scope limit"))
			}
			parser = &styleParser{layers: map[string]int{}}
			parsers[scope] = parser
		}
		if source != "" {
			content, ok := opts.Stylesheets[source]
			if !ok {
				if opts.StylesheetExcluded != nil && opts.StylesheetExcluded(source) {
					excludedDependency = true
					if excludedSource == "" {
						excludedSource = source
					}
					panic(vm.NewTypeError("stylesheet excluded by policy: " + source))
				}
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
		before := len(parser.rules)
		beforeSteps := parser.steps
		if err := parser.parse(body, "", nil, nil, nil, "", 0); err != nil {
			panic(vm.NewTypeError(err.Error()))
		}
		steps += parser.steps - beforeSteps
		rules += len(parser.rules) - before
		if steps > 40000 || rules > 20000 {
			panic(vm.NewTypeError("CSS rule limit"))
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
	_, err := vm.RunScript("basecrawler:computed-style", styleSelectorsSrc+computedStyleSrc)
	if err != nil {
		return fmt.Errorf("install computed style: %w", err)
	}
	return nil
}
