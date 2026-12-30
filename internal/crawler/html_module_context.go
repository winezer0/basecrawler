package crawler

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/winezer0/basecrawler/fetcher"
	"golang.org/x/net/html"
)

// An observed HTML module entry belongs to its document, while its imported
// resource bodies remain globally cached by URL. The entry only loads script
// URLs actually present in the page; dependencies still use the scoped scheduler.
func (c *Crawler) rememberHTMLModuleEntry(doc *html.Node, res *fetcher.Response, baseURL *url.URL, t task) {
	if !c.opts.RouteExec || !c.opts.ExtractChunkGraph || doc == nil || res.Truncated || res.StatusCode < 200 || res.StatusCode >= 300 {
		return
	}
	var scripts []string
	classic := false
	asyncExternal := false
	seen := map[string]bool{}
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "template" || n.Data == "noscript") {
			return // Inert markup is not an executable page entry.
		}
		if n.Type == html.ElementNode && n.Data == "script" {
			var kind, src string
			async, nomodule := false, false
			for _, a := range n.Attr {
				switch a.Key {
				case "type":
					kind = strings.ToLower(strings.TrimSpace(a.Val))
				case "src":
					src = a.Val
				case "async":
					async = true
				case "nomodule":
					nomodule = true
				}
			}
			asyncExternal = asyncExternal || async && src != ""
			if kind == "module" && src != "" && !async {
				if u, ok := c.frontier.Resolve(src, baseURL); ok && !seen[u.String()] {
					seen[u.String()] = true
					literal, _ := json.Marshal(u.String())
					scripts = append(scripts, "import "+string(literal)+";")
				}
			}
			if !async && !nomodule && (kind == "" || kind == "text/javascript" || kind == "application/javascript") {
				classic = true
			}
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(doc)
	if asyncExternal {
		// Source order does not establish execution order for external async scripts.
		// Keep fetching their observed URLs, but never promote them into the synthetic
		// page entry; report the missing ordering evidence for acceptance diagnostics.
		c.noteCompletion("execution_async_script_order_unobserved", 1)
	}
	classicEntry := len(scripts) == 0 && classic && !asyncExternal
	if classicEntry {
		c.mu.Lock()
		_, existing := c.moduleBodies[res.URL.String()+"#basecrawler-turbopack-bootstrap"]
		c.mu.Unlock()
		if existing {
			return // Retain the already observed execution entry and its snapshot.
		}
	}
	if len(scripts) == 0 && !classicEntry {
		return
	}
	t.documentURL, t.documentBase, t.documentHTML = res.URL, baseURL, res.Body
	t.cookieContext = c.observedDocumentCookies(res, t)
	key := res.URL.String() + "#basecrawler-html-module-entry"
	if classicEntry {
		key = res.URL.String() + "#basecrawler-html-classic-entry"
		scripts = []string{"export const documentEntry = true;"}
	}
	c.rememberModuleBody(key, []byte(strings.Join(scripts, "\n")), t)
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, cached := c.moduleBodies[key]; !cached {
		return
	}
	if c.modulePageEntries == nil {
		c.modulePageEntries = map[string]bool{}
	}
	if c.moduleDocumentEntries == nil {
		c.moduleDocumentEntries = map[string]string{}
		c.moduleDocumentScripts = map[string]map[string]bool{}
	}
	c.modulePageEntries[key] = true
	c.moduleDocumentEntries[res.URL.String()] = key
	c.moduleDocumentScripts[res.URL.String()] = seen
	if classicEntry {
		if ordered := c.observedDeferredScripts(doc, baseURL); len(ordered) > 1 {
			if c.moduleDeferredScripts == nil {
				c.moduleDeferredScripts = map[string][]string{}
			}
			c.moduleDeferredScripts[key] = ordered
		}
	}
}
