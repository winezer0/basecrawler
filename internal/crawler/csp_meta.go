package crawler

import (
	"net/http"
	"strings"

	"golang.org/x/net/html"

	"github.com/winezer0/basecrawler/internal/csp"
)

// metaPolicyHeaders adapts active head meta policies to the existing parser.
// Meta report-only and reporting/inbound directives are not effective policies.
func metaPolicyHeaders(doc *html.Node) http.Header {
	h := http.Header{}
	var walk func(*html.Node, bool)
	walk = func(n *html.Node, head bool) {
		if n.Type == html.ElementNode {
			if n.Data == "template" {
				return
			}
			head = head || n.Data == "head"
			if head && n.Data == "meta" {
				var equiv, content string
				for _, a := range n.Attr {
					switch a.Key {
					case "http-equiv":
						equiv = a.Val
					case "content":
						content = a.Val
					}
				}
				if strings.EqualFold(strings.TrimSpace(equiv), "Content-Security-Policy") {
					for _, policy := range csp.Parse([]string{content}, nil, nil, nil).Policies {
						var directives []string
						for _, d := range policy.Directives {
							switch d.Name {
							case "report-uri", "report-to", "frame-ancestors", "sandbox":
								continue
							}
							directives = append(directives, d.Name+" "+strings.Join(d.Values, " "))
						}
						h.Add("Content-Security-Policy", strings.Join(directives, "; "))
					}
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, head)
		}
	}
	if doc != nil {
		walk(doc, false)
	}
	return h
}
