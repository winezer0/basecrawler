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

// Path-relative client calls use the observed document, not the script/map
// directory. Explicit location.origin constructors bind to the actual document
// origin, independently of HTML base elements and script/CDN origins. Unknown
// constructor bases remain clues; module/map resources retain their own bases.
func resolveDocumentRequestURLs(requests []base.Request, documentBase *url.URL, documents ...*url.URL) []base.Request {
	document := documentBase
	if len(documents) > 0 && documents[0] != nil {
		document = documents[0]
	}
	if documentBase == nil && document == nil {
		return requests
	}
	var resolved []base.Request
	for i, request := range requests {
		if request.Kind == base.KindDocumentOrigin && document != nil && document.Scheme == "about" {
			if resolved == nil {
				resolved = append([]base.Request(nil), requests...)
			}
			resolved[i].Kind = base.KindUnresolvedOrigin
			resolved[i].Confidence = "clue"
			continue
		}
		if request.Kind == base.KindDocumentOrigin && document != nil && document.Host != "" && (document.Scheme == "http" || document.Scheme == "https") {
			reference, err := url.Parse(request.Raw)
			if err == nil && !reference.IsAbs() && reference.Host == "" {
				if resolved == nil {
					resolved = append([]base.Request(nil), requests...)
				}
				origin := &url.URL{Scheme: document.Scheme, Host: document.Host}
				resolved[i].Raw = origin.ResolveReference(reference).String()
				resolved[i].Kind = ""
			}
			continue
		}
		if documentBase == nil {
			continue
		}
		if request.Raw == "" || strings.HasPrefix(request.Raw, "/") ||
			request.Evidence != "request-call" || request.Confidence == "template" ||
			!strings.HasPrefix(request.Source, "js-ast:") && request.Source != "sourcemap:content" {
			continue
		}
		reference, err := url.Parse(request.Raw)
		if err != nil || reference.IsAbs() {
			continue
		}
		if resolved == nil {
			resolved = append([]base.Request(nil), requests...)
		}
		resolved[i].Raw = documentBase.ResolveReference(reference).String()
	}
	if resolved != nil {
		return resolved
	}
	return requests
}

func (c *Crawler) contextRequests(res *fetcher.Response, t task, doc *html.Node, resolutionBase *url.URL) []base.Request {
	if !c.opts.ExtractJS {
		return nil
	}
	if doc == nil {
		if t.documentURL != nil && t.documentURL.Scheme == "about" {
			return nil // An inline frame's location is not its inherited base URL.
		}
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
