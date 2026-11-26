package routeexec

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"

	"github.com/dop251/goja"
	"golang.org/x/net/html"
)

// Deferred page modules see parser-executed classic initialization scripts.
// Only an entry actually observed in this document can replay its scripts;
// arbitrary downloaded dependencies must not inherit unrelated page code.
func installModuleDocumentBootstrap(vm *goja.Runtime, opts ExecOptions) error {
	if opts.SourceURL == opts.DocumentURL+"#basecrawler-html-classic-entry" {
		return installClassicDocumentBootstrap(vm, opts)
	}
	if len(opts.DocumentHTML) == 0 {
		return nil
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
	if opts.DocumentBase != "" {
		if actual, e := url.Parse(opts.DocumentBase); e == nil {
			base = base.ResolveReference(actual)
		}
	}
	var scripts []string
	observed := false
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "template" || n.Data == "noscript") {
			return
		}
		if n.Type == html.ElementNode && n.Data == "script" {
			kind, src := "", ""
			external, nomodule, async := false, false, false
			for _, a := range n.Attr {
				switch a.Key {
				case "type":
					kind = strings.ToLower(strings.TrimSpace(a.Val))
				case "src":
					src = a.Val
					external = true
				case "nomodule":
					nomodule = true
				case "async":
					async = true
				}
			}
			if kind == "module" && external && !async {
				if ref, e := url.Parse(src); e == nil {
					entry := base.ResolveReference(ref).String()
					observed = observed || entry == opts.SourceURL || opts.SourceURL == opts.DocumentURL+"#basecrawler-html-module-entry"
				}
			}
			if external || nomodule || (kind != "" && kind != "text/javascript" && kind != "application/javascript") {
				return
			}
			var body strings.Builder
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == html.TextNode {
					body.WriteString(child.Data)
				}
			}
			if strings.TrimSpace(body.String()) != "" {
				scripts = append(scripts, body.String())
			}
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(doc)
	if !observed {
		return nil
	}
	for i, script := range scripts {
		if _, err := vm.RunScript(fmt.Sprintf("%s#classic-%d", opts.DocumentURL, i+1), script); err != nil {
			return fmt.Errorf("execute document initialization script: %w", err)
		}
	}
	return nil
}
