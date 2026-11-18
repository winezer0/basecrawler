package crawler

import (
	"net/url"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/fetcher"
	"github.com/winezer0/basecrawler/internal/jscontext"
	"github.com/winezer0/basecrawler/parse"
	"golang.org/x/net/html"
)

func (c *Crawler) contextRequests(res *fetcher.Response, t task, doc *html.Node, resolutionBase *url.URL) []base.Request {
	if !c.opts.ExtractJS {
		return nil
	}
	if doc == nil {
		if !parse.LooksLikeJS(res.ContentType, res.URL.Path) {
			return nil
		}
		return jscontext.Extract(res.Body, t.documentURL, t.documentBase)
	}
	var out []base.Request
	document := res.URL
	documentBase := resolutionBase
	if t.resourceDepth > 0 && t.documentURL != nil {
		document = t.documentURL
		documentBase = t.documentBase
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "script" {
			kind := ""
			for _, a := range n.Attr {
				if a.Key == "src" && a.Val != "" {
					return
				}
				if a.Key == "type" {
					kind = strings.ToLower(a.Val)
				}
			}
			if kind != "" && kind != "module" && kind != "text/javascript" && kind != "application/javascript" {
				return
			}
			var source strings.Builder
			for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
				if ch.Type == html.TextNode {
					source.WriteString(ch.Data)
				}
			}
			out = append(out, jscontext.Extract([]byte(source.String()), document, documentBase)...)
			return
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(doc)
	return out
}
