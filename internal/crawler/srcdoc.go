package crawler

import (
	"net/url"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/frontier"
	"github.com/winezer0/basecrawler/parse"
	"golang.org/x/net/html"
)

const (
	srcdocMaxDocuments = 16
	srcdocMaxBytes     = 256 << 10
	srcdocMaxDepth     = 4
	srcdocMaxNodes     = 16384
)

type srcdocDocument struct {
	doc     *html.Node
	parent  int
	scripts bool
}

type srcdocCollector struct {
	documents    []srcdocDocument
	bytes, nodes int
	limited      bool
}

// srcdocTasks extracts literal contracts from independent inline documents.
// about:srcdoc is not the parent's location: no parent VM, DOM, cookie or
// execution-order state is assigned to the child.
func (c *Crawler) srcdocTasks(doc *html.Node, inheritedBase *url.URL, referer string, parent task) []task {
	collector := &srcdocCollector{}
	collector.visit(doc, -1, 0, true, true)
	if collector.limited {
		c.noteCompletion("srcdoc_parse_limit", 1)
	}
	var next []task
	bases := make([]*url.URL, len(collector.documents))
	for i, document := range collector.documents {
		documentBase := inheritedBase
		if document.parent >= 0 {
			documentBase = bases[document.parent]
		}
		if href := parse.BaseHref(document.doc); href != "" {
			if resolved, ok := frontier.Normalize(href, documentBase); ok {
				documentBase = resolved
			}
		}
		bases[i] = documentBase
		opts := c.parseOptions(referer)
		opts.SkipJS = opts.SkipJS || !document.scripts
		requests := parse.ParseHTMLNode(document.doc, opts)
		if document.scripts && srcdocHasScripts(document.doc) {
			c.noteCompletion("execution_srcdoc_context_unobserved", 1)
		}
		requests = c.eligibleSrcdocRequests(requests, documentBase, referer, parent)
		tasks := c.toTasks(requests, documentBase, parent.depth+1, referer, true)
		for j := range tasks {
			tasks[j].documentURL = &url.URL{Scheme: "about", Opaque: "srcdoc"}
			tasks[j].documentBase = documentBase
			if c.opts.MaxResourceDepth > 0 && resourceTask(tasks[j]) {
				tasks[j].depth = parent.depth
				tasks[j].resourceDepth = parent.resourceDepth + resourceDepthIncrement(base.Request{
					Raw: tasks[j].url.String(), Source: tasks[j].source, Attribute: tasks[j].attribute, Kind: tasks[j].kind,
				})
			}
		}
		next = append(next, tasks...)
	}
	return next
}

func srcdocHasScripts(node *html.Node) bool {
	if node.Type == html.ElementNode && node.Data == "script" {
		return true
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if srcdocHasScripts(child) {
			return true
		}
	}
	return false
}

func (c *Crawler) eligibleSrcdocRequests(requests []base.Request, documentBase *url.URL, referer string, parent task) []base.Request {
	var eligible []base.Request
	for _, request := range requests {
		// Neither location.origin nor an empty form action denotes the parent.
		if request.Kind == base.KindDocumentOrigin || request.Raw == "" {
			continue
		}
		resource := c.opts.MaxResourceDepth > 0 && resourceRequest(request)
		allowed := c.opts.MaxDepth <= 0 || parent.depth+1 <= c.opts.MaxDepth
		if resource {
			allowed = parent.resourceDepth+resourceDepthIncrement(request) <= c.opts.MaxResourceDepth
		}
		if !allowed {
			c.recordDiscovery(request, documentBase, parent.depth+1, referer)
			c.reportConcreteCandidate(request, documentBase, parent.depth+1, referer)
			c.noteCompletion("srcdoc_depth_boundary", 1)
			continue
		}
		eligible = append(eligible, request)
	}
	return eligible
}

func (s *srcdocCollector) visit(node *html.Node, parent, depth int, scripts, forms bool) {
	if s.nodes >= srcdocMaxNodes {
		s.limited = true
		return
	}
	s.nodes++
	if node.Type == html.ElementNode {
		if node.Data == "template" || node.Data == "noscript" {
			return
		}
		if node.Data == "iframe" {
			if source, present := base.AttrVal(node, "srcdoc"); present {
				s.frame(node, source, parent, depth, scripts, forms)
				return
			}
		}
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		s.visit(child, parent, depth, scripts, forms)
		if s.nodes >= srcdocMaxNodes {
			s.limited = true
			break
		}
	}
}

func (s *srcdocCollector) frame(node *html.Node, source string, parent, depth int, scripts, forms bool) {
	if len(s.documents) >= srcdocMaxDocuments || depth >= srcdocMaxDepth || len(source) > srcdocMaxBytes-s.bytes {
		s.limited = true
		return
	}
	s.bytes += len(source)
	child, err := html.Parse(strings.NewReader(source))
	if err != nil {
		s.limited = true
		return
	}
	if sandbox, present := base.AttrVal(node, "sandbox"); present {
		tokens := " " + strings.Join(strings.Fields(strings.ToLower(sandbox)), " ") + " "
		scripts = scripts && strings.Contains(tokens, " allow-scripts ")
		forms = forms && strings.Contains(tokens, " allow-forms ")
	}
	// Prune before extraction, so disabled scripts and inert markup cannot create
	// request candidates. The byte budget bounds the transient parsed tree.
	if !s.prune(child, scripts, forms) {
		return
	}
	index := len(s.documents)
	s.documents = append(s.documents, srcdocDocument{doc: child, parent: parent, scripts: scripts})
	s.visit(child, index, depth+1, scripts, forms)
}

func (s *srcdocCollector) prune(node *html.Node, scripts, forms bool) bool {
	if s.nodes >= srcdocMaxNodes {
		s.limited = true
		return false
	}
	s.nodes++
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		if child.Type == html.ElementNode && (child.Data == "template" || child.Data == "noscript" || child.Data == "script" && !scripts) {
			node.RemoveChild(child)
		} else {
			if child.Type == html.ElementNode && (!scripts || !forms) {
				attributes := child.Attr[:0]
				for _, attribute := range child.Attr {
					if !forms && attribute.Key == "formaction" || !scripts && strings.HasPrefix(attribute.Key, "hx-") {
						continue
					}
					attributes = append(attributes, attribute)
				}
				child.Attr = attributes
			}
			if child.Type == html.ElementNode && child.Data == "form" && !forms {
				// Keep ordinary descendants without exposing a disabled action.
				child.Data, child.Attr = "div", nil
			}
			if !s.prune(child, scripts, forms) {
				return false
			}
		}
		child = next
	}
	return true
}
