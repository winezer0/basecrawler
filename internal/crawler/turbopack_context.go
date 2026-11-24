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
	hasBootstrap := false
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "template" || n.Data == "noscript") {
			return
		}
		if n.Type == html.ElementNode && n.Data == "script" {
			for _, a := range n.Attr {
				if a.Key == "src" {
					return
				}
				if a.Key == "type" && a.Val != "" && !strings.EqualFold(a.Val, "text/javascript") && !strings.EqualFold(a.Val, "application/javascript") {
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
				hasBootstrap = true
			}
			// Streaming DOM patches and initialization scripts can be required
			// before hydration. Preserve observed classic scripts in document order.
			if strings.TrimSpace(text) != "" {
				scripts = append(scripts, text)
			}
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(doc)
	if !hasBootstrap {
		return
	}
	t.documentURL = res.URL
	t.documentBase = baseURL
	t.documentHTML = res.Body
	c.rememberModuleBody(res.URL.String()+"#basecrawler-turbopack-bootstrap", []byte(strings.Join(scripts, "\n;\n")), t)
}
