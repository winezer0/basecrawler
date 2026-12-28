package routeexec

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/dop251/goja"
	"golang.org/x/net/html"
)

// installClassicDocumentBootstrap executes only scripts observed in this document.
// External inputs use the normal scoped HTTP scheduler; the VM never downloads.
func installClassicDocumentBootstrap(vm *goja.Runtime, opts ExecOptions) error {
	deadline := opts.executionDeadline
	if deadline.IsZero() {
		deadline = time.Now().Add(opts.Timeout)
	}
	if len(opts.DocumentHTML) > maxDocumentBytes {
		return ErrDocumentLimit
	}
	doc, err := html.Parse(bytes.NewReader(opts.DocumentHTML))
	if err != nil {
		return err
	}
	base, err := url.Parse(opts.DocumentURL)
	if err != nil || base.Host == "" {
		return nil
	}
	if ref, e := url.Parse(opts.DocumentBase); e == nil && opts.DocumentBase != "" {
		base = base.ResolveReference(ref)
	}
	type script struct {
		name, body string
		node       goja.Value
	}
	nodes, err := observedClassicScriptNodes(vm, doc)
	if err != nil {
		return err
	}
	var immediate, deferred []script
	var missing bool
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "template" || n.Data == "noscript") {
			return
		}
		if n.Type == html.ElementNode && n.Data == "script" {
			kind, src := "", ""
			async, nomodule, deferScript, external := false, false, false, false
			for _, attr := range n.Attr {
				switch attr.Key {
				case "type":
					kind = strings.ToLower(strings.TrimSpace(attr.Val))
				case "src":
					src, external = attr.Val, true
				case "async":
					async = true
				case "nomodule":
					nomodule = true
				case "defer":
					deferScript = true
				}
			}
			if async || nomodule || (kind != "" && kind != "text/javascript" && kind != "application/javascript") {
				return
			}
			item := script{name: opts.DocumentURL + "#classic-inline", node: nodes[n]}
			if external {
				ref, e := url.Parse(src)
				if e != nil || src == "" {
					return
				}
				item.name = base.ResolveReference(ref).String()
				body, ok := opts.Modules[item.name]
				if !ok {
					missing = true
					if opts.OnDependency != nil {
						opts.OnDependency(item.name)
					}
					return
				}
				item.body = string(body)
			} else {
				for child := n.FirstChild; child != nil; child = child.NextSibling {
					if child.Type == html.TextNode {
						item.body += child.Data
					}
				}
			}
			if external && deferScript {
				deferred = append(deferred, item)
			} else {
				immediate = append(immediate, item)
			}
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(doc)
	// Never execute later scripts against a fabricated missing initialization.
	if missing {
		return ErrDependencyPending
	}
	for _, item := range append(immediate, deferred...) {
		if opts.MaxSourceBytes > 0 && len(item.body) > opts.MaxSourceBytes {
			return ErrSourceLimit
		}
		originalImport := vm.Get("__import")
		importer, callable := goja.AssertFunction(originalImport)
		if callable {
			_ = vm.Set("__import", func(call goja.FunctionCall) goja.Value {
				id := call.Argument(0).String()
				if parent, e := url.Parse(item.name); e == nil {
					if ref, e := url.Parse(id); e == nil {
						id = parent.ResolveReference(ref).String()
					}
				}
				value, e := importer(goja.Undefined(), vm.ToValue(id))
				if e != nil {
					panic(e)
				}
				return value
			})
		}
		program, runErr := compileClassicScript(item.name, []byte(item.body), opts, deadline)
		if runErr == nil {
			_, runErr = runObservedClassicScript(vm, program, item.node)
		}
		if callable {
			_ = vm.Set("__import", originalImport)
		}
		if err := runErr; err != nil {
			return fmt.Errorf("execute observed classic script %s: %w", item.name, err)
		}
	}
	return nil
}
