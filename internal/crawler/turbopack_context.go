package crawler

import (
	"net/url"
	"strings"

	"github.com/winezer0/basecrawler/fetcher"
	"golang.org/x/net/html"
)

// Keep actual inline bootstrap code for the existing bounded dependency replay.
// No runtime ids, deployment paths or request URLs are inferred from text.
func (c *Crawler) rememberTurbopackBootstrap(doc *html.Node, res *fetcher.Response, baseURL *url.URL, t task) {
	if !c.opts.RouteExec || !c.opts.ExtractChunkGraph || doc == nil || res.Truncated || res.StatusCode < 200 || res.StatusCode >= 300 {
		return
	}
	var scripts []string
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "script" {
			for _, a := range n.Attr {
				if a.Key == "src" {
					return
				}
				if a.Key == "type" && a.Val != "" && a.Val != "text/javascript" && a.Val != "application/javascript" {
					return
				}
			}
			var content strings.Builder
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == html.TextNode {
					content.WriteString(child.Data)
				}
			}
			text := content.String()
			if strings.Contains(text, "TURBOPACK") && strings.Contains(text, "runtimeModuleIds") {
				scripts = append(scripts, text)
			}
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(doc)
	if len(scripts) == 0 {
		return
	}
	t.documentURL = res.URL
	t.documentBase = baseURL
	c.rememberModuleBody(res.URL.String()+"#basecrawler-turbopack-bootstrap", []byte(strings.Join(scripts, "\n;\n")), t)
}
