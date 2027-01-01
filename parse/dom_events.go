package parse

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsast"
	"github.com/winezer0/basecrawler/internal/jsext"
	static "github.com/winezer0/basecrawler/internal/jsext/goja"
	"golang.org/x/net/html"
)

var domEventSelector = regexp.MustCompile(`^(?:[a-zA-Z][a-zA-Z0-9_-]*)?(?:[.#][a-zA-Z0-9_-]+)?$`)

// ParseDOMEvents recovers conditional GET contracts from active inline scripts
// and document-owned elements. It never executes scripts or changes scheduling.
func ParseDOMEvents(doc *html.Node, documentURL *url.URL) ([]base.Request, error) {
	if doc == nil || documentURL == nil {
		return nil, nil
	}
	var scripts []string
	var nodes []*html.Node
	count, size := 0, 0
	var visit func(*html.Node)
	visit = func(node *html.Node) {
		count++
		if count > 8192 {
			return
		}
		if node.Type == html.ElementNode {
			if node.Data == "template" || node.Data == "noscript" {
				return
			}
			nodes = append(nodes, node)
			if node.Data == "script" {
				attrs := domEventAttributes(node)
				if attrs == nil {
					return
				}
				kind := strings.ToLower(strings.TrimSpace(attrs["type"]))
				_, nomodule := attrs["nomodule"]
				if attrs["src"] == "" && !nomodule && (kind == "" || kind == "text/javascript" || kind == "application/javascript") {
					var text strings.Builder
					for child := node.FirstChild; child != nil; child = child.NextSibling {
						if child.Type == html.TextNode {
							text.WriteString(child.Data)
						}
					}
					size += text.Len()
					if size <= 128<<10 && len(scripts) < 32 {
						scripts = append(scripts, text.String())
					}
				}
				return
			}
		}
		for child := node.FirstChild; child != nil && count <= 8192; child = child.NextSibling {
			visit(child)
		}
	}
	visit(doc)
	if count > 8192 || size > 128<<10 || len(scripts) >= 32 {
		return nil, &static.AnalysisError{Kind: "dom_event_limit", Err: fmt.Errorf("document event evidence exceeds budget")}
	}
	if len(scripts) == 0 {
		return nil, nil
	}
	pathname := *documentURL
	pathname.RawQuery, pathname.Fragment, pathname.ForceQuery = "", "", false
	attributeCache := map[*html.Node]map[string]string{}
	selectorCache := map[string][]static.DOMEventTarget{}
	context := static.DOMEventContext{PathnameURL: pathname.String(), Select: func(selector string) []static.DOMEventTarget {
		if targets, cached := selectorCache[selector]; cached {
			return targets
		}
		if selector == "" || !domEventSelector.MatchString(selector) {
			return nil // Complex selectors require a proper selector proof.
		}
		var targets []static.DOMEventTarget
		for _, node := range nodes {
			attrs, cached := attributeCache[node]
			if !cached {
				attrs = domEventAttributes(node)
				attributeCache[node] = attrs
			}
			if attrs == nil || !domEventMatches(node, attrs, selector) {
				continue
			}
			if _, disabled := attrs["disabled"]; disabled {
				continue
			}
			if _, hidden := attrs["hidden"]; hidden {
				continue
			}
			if _, inert := attrs["inert"]; inert {
				continue
			}
			leaf := true
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == html.ElementNode {
					leaf = false
				}
			}
			targets = append(targets, static.DOMEventTarget{Attributes: attrs, Leaf: leaf})
			if strings.Contains(selector, "#") && len(targets) > 1 {
				return nil // Duplicate IDs have selector-engine-specific ownership.
			}
			if len(targets) > 64 {
				break
			}
		}
		selectorCache[selector] = targets
		return targets
	}}
	var problem error
	adapter := jsast.AdaptReporting([]jsast.Engine{{Name: "goja:dom-event", Parse: func(src []byte) ([]jsext.Request, error) {
		return static.ExtractDOMEvents(src, context)
	}}}, func(err error) { problem = err })
	requests, _ := adapter(strings.Join(scripts, "\n;\n"))
	return requests, problem
}

func domEventAttributes(node *html.Node) map[string]string {
	attrs := map[string]string{}
	for _, attr := range node.Attr {
		if _, duplicate := attrs[attr.Key]; duplicate {
			return nil
		}
		attrs[attr.Key] = attr.Val
	}
	return attrs
}

func domEventMatches(node *html.Node, attrs map[string]string, selector string) bool {
	index := strings.IndexAny(selector, ".#")
	tag := selector
	if index >= 0 {
		tag = selector[:index]
	}
	if tag != "" && node.Data != strings.ToLower(tag) {
		return false
	}
	if index < 0 {
		return true
	}
	value := selector[index+1:]
	if selector[index] == '#' {
		return attrs["id"] == value
	}
	for _, class := range strings.Fields(attrs["class"]) {
		if class == value {
			return true
		}
	}
	return false
}
