package routeexec

import (
	"fmt"
	"strconv"

	"github.com/dop251/goja"
	"golang.org/x/net/html"
)

// The active classic script is VM-local and never carried into promise jobs.
type classicScriptContext struct{ current goja.Value }

func (c *classicScriptContext) CurrentScript() goja.Value {
	if c.current == nil {
		return goja.Null()
	}
	return c.current
}
func (c *classicScriptContext) Grab() interface{}   { return nil }
func (c *classicScriptContext) Resumed(interface{}) { c.current = nil }
func (c *classicScriptContext) Exited()             {}

func installCurrentScript(vm *goja.Runtime) error {
	state := &classicScriptContext{}
	vm.SetAsyncContextTracker(state)
	return vm.Set("__classicScriptContext", state)
}

// Capture node identities before script-driven DOM mutations change the list.
// Both trees were parsed from the same observed document by the HTML parser.
func observedClassicScriptNodes(vm *goja.Runtime, doc *html.Node) (map[*html.Node]goja.Value, error) {
	if _, err := currentScriptState(vm); err != nil {
		return nil, err
	}
	list := vm.Get("document").ToObject(vm).Get("scripts").ToObject(vm)
	count := list.Get("length").ToInteger()
	if count < 0 || count > maxDocumentNodes {
		return nil, ErrDocumentLimit
	}
	nodes := map[*html.Node]goja.Value{}
	index := 0
	var visit func(*html.Node) error
	visit = func(node *html.Node) error {
		if node.Type == html.ElementNode && node.Data == "template" && node.Namespace == "" {
			return nil
		}
		if node.Type == html.ElementNode && node.Data == "script" {
			value := list.Get(strconv.Itoa(index))
			index++
			if value == nil || goja.IsNull(value) || goja.IsUndefined(value) {
				return fmt.Errorf("observed script DOM does not match its document")
			}
			nodes[node] = value
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			if err := visit(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(doc); err != nil {
		return nil, err
	}
	if int64(index) != count {
		return nil, fmt.Errorf("observed script count does not match its document")
	}
	return nodes, nil
}

func runObservedClassicScript(vm *goja.Runtime, program *goja.Program, node goja.Value) (goja.Value, error) {
	state, err := currentScriptState(vm)
	if err != nil {
		return nil, err
	}
	previous := state.current
	state.current = node
	defer func() { state.current = previous }()
	return vm.RunProgram(program)
}

func currentScriptState(vm *goja.Runtime) (*classicScriptContext, error) {
	value := vm.Get("__classicScriptContext")
	if value != nil {
		if state, ok := value.Export().(*classicScriptContext); ok {
			return state, nil
		}
	}
	return nil, fmt.Errorf("%w: observed classic script document unavailable", ErrExecutionPending)
}
