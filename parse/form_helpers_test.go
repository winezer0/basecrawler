package parse

import (
	"fmt"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func parseFormHTMLRaw(src string) (*html.Node, error) {
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return nil, err
	}
	var form *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "form" {
			form = n
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	if form == nil {
		return nil, fmt.Errorf("no form")
	}
	return form, nil
}

func parseFormHTML(t *testing.T, src string) *html.Node {
	t.Helper()
	form, err := parseFormHTMLRaw(src)
	if err != nil {
		t.Fatalf("parse form: %v", err)
	}
	return form
}
