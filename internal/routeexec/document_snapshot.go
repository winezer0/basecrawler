package routeexec

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/dop251/goja"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const maxDocumentBytes = 4 << 20
const maxDocumentNodes = 20000

var ErrDocumentLimit = errors.New("document snapshot exceeds execution limit")

type documentNode struct {
	Type       int               `json:"type"`
	Name       string            `json:"name"`
	Data       string            `json:"data,omitempty"`
	Namespace  string            `json:"namespace,omitempty"`
	Attributes map[string]string `json:"attrs,omitempty"`
	Parent     int               `json:"parent"`
}

// The HTML parser supplies implied elements and decoded attributes/text. No
// script executes during parsing and resource attributes never initiate HTTP.
func documentSnapshot(body []byte) ([]documentNode, error) {
	if len(body) > maxDocumentBytes {
		return nil, ErrDocumentLimit
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	return serializeDocumentNodes(doc)
}

func serializeDocumentNodes(doc *html.Node) ([]documentNode, error) {
	nodes := []documentNode{}
	types := map[html.NodeType]int{html.DocumentNode: 9, html.ElementNode: 1, html.TextNode: 3, html.CommentNode: 8, html.DoctypeNode: 10}
	var visit func(*html.Node, int, int) error
	visit = func(n *html.Node, parent, depth int) error {
		if len(nodes) >= maxDocumentNodes || depth > 256 {
			return ErrDocumentLimit
		}
		typ, ok := types[n.Type]
		if !ok {
			return fmt.Errorf("unsupported HTML node type %d", n.Type)
		}
		record := documentNode{Type: typ, Name: n.Data, Namespace: n.Namespace, Parent: parent}
		if typ == 3 || typ == 8 {
			record.Data = n.Data
			record.Name = ""
		}
		if len(n.Attr) > 0 {
			record.Attributes = map[string]string{}
			for _, a := range n.Attr {
				key := a.Key
				if a.Namespace != "" {
					key = a.Namespace + ":" + key
				}
				if _, exists := record.Attributes[key]; !exists {
					record.Attributes[key] = a.Val
				}
			}
		}
		index := len(nodes)
		nodes = append(nodes, record)
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if err := visit(child, index, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(doc, -1, 0); err != nil {
		return nil, err
	}
	return nodes, nil
}

func installDocumentDOM(vm *goja.Runtime, opts ExecOptions) error {
	if err := installBrowserRandom(vm); err != nil {
		return err
	}
	if opts.DocumentHTML == nil {
		return installDocumentCookie(vm, opts)
	}
	_ = vm.Set("__parseDocumentFragment", func(call goja.FunctionCall) goja.Value {
		markup := call.Argument(0).String()
		if len(markup) > maxDocumentBytes {
			panic(vm.NewTypeError("HTML fragment exceeds execution limit"))
		}
		name := call.Argument(1).String()
		namespace := call.Argument(2).String()
		if namespace == "http://www.w3.org/1999/xhtml" {
			namespace = ""
		} else if namespace == "http://www.w3.org/2000/svg" {
			namespace = "svg"
		} else if namespace == "http://www.w3.org/1998/Math/MathML" {
			namespace = "math"
		}
		context := &html.Node{Type: html.ElementNode, Data: name, DataAtom: atom.Lookup([]byte(name)), Namespace: namespace}
		children, err := html.ParseFragment(bytes.NewBufferString(markup), context)
		if err != nil {
			panic(vm.NewTypeError("invalid HTML fragment: " + err.Error()))
		}
		root := &html.Node{Type: html.DocumentNode}
		for _, child := range children {
			root.AppendChild(child)
		}
		nodes, err := serializeDocumentNodes(root)
		if err != nil {
			panic(vm.NewTypeError(err.Error()))
		}
		encoded, err := json.Marshal(nodes)
		if err != nil {
			panic(vm.NewTypeError(err.Error()))
		}
		return vm.ToValue(string(encoded))
	})
	if err := installCurrentScript(vm); err != nil {
		return err
	}
	nodes, err := documentSnapshot(opts.DocumentHTML)
	if err != nil {
		if errors.Is(err, ErrDocumentLimit) && opts.OnLimit != nil {
			opts.OnLimit("document_snapshot_limit")
		}
		return fmt.Errorf("prepare document snapshot: %w", err)
	}
	encoded, err := json.Marshal(nodes)
	if err != nil {
		return err
	}
	_ = vm.Set("__documentSnapshotJSON", string(encoded))
	_ = vm.Set("__observedDocumentURL", opts.DocumentURL)
	_ = vm.Set("__observedDocumentBase", opts.DocumentBase)
	_, err = vm.RunScript("basecrawler:document", domNodesSrc+domSelectorsSrc+inlineStyleSrc+domElementsSrc+domTemplateSrc+domSelectSrc+domSnapshotSrc+domNamespaceSrc+formDataSrc)
	if err != nil {
		return fmt.Errorf("install document DOM: %w", err)
	}
	if err := installDocumentCookie(vm, opts); err != nil {
		return err
	}
	if err := installComputedStyle(vm, opts); err != nil {
		return err
	}
	_, err = vm.RunScript("basecrawler:intersection", "var __observedDocumentFetch=true;"+layoutDiagnosticsSrc+virtualGeometrySrc+scrollGeometrySrc+intersectionObserverSrc+mutationObserverSrc)
	if err == nil && opts.ExploreInteractions {
		_, err = vm.RunScript("basecrawler:interactions", interactionSrc)
	}
	return err
}
