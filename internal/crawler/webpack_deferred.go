package crawler

import (
	"net/url"
	"strings"

	"github.com/winezer0/basecrawler/parse"
	"golang.org/x/net/html"
)

// Association initially covers documents containing only external classic defer
// scripts. Inline, module or async code can change the registry or its order.
func (c *Crawler) observedDeferredScripts(doc *html.Node, baseURL *url.URL) []string {
	var out []string
	valid := true
	seen := map[string]bool{}
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if !valid {
			return
		}
		if n.Type == html.ElementNode && (n.Data == "template" || n.Data == "noscript") {
			return
		}
		if n.Type == html.ElementNode && n.Data == "script" {
			kind, src := "", ""
			deferScript, async, nomodule := false, false, false
			for _, a := range n.Attr {
				switch a.Key {
				case "type":
					kind = strings.ToLower(strings.TrimSpace(a.Val))
				case "src":
					src = a.Val
				case "defer":
					deferScript = true
				case "async":
					async = true
				case "nomodule":
					nomodule = true
				}
			}
			if nomodule {
				return
			}
			if kind != "" && kind != "text/javascript" && kind != "application/javascript" && kind != "module" {
				return
			}
			if async || !deferScript || src == "" || kind == "module" {
				valid = false
				return
			}
			u, ok := c.frontier.Resolve(src, baseURL)
			if !ok || seen[u.String()] || len(out) >= 32 {
				valid = false
				return
			}
			seen[u.String()] = true
			out = append(out, u.String())
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(doc)
	if !valid {
		return nil
	}
	return out
}

func (c *Crawler) deferredWebpackChunks(source string) []parse.Chunk {
	c.mu.Lock()
	if c.moduleDeferredDone[source] || len(c.moduleDeferredScripts[source]) < 2 {
		c.mu.Unlock()
		return nil
	}
	urls := append([]string(nil), c.moduleDeferredScripts[source]...)
	bodies := make([][]byte, 0, len(urls))
	for _, key := range urls {
		body, ok := c.moduleBodies[key]
		if !ok || c.moduleStyles[key] {
			c.mu.Unlock()
			return nil
		}
		// A body first cached under another document cannot establish ownership.
		entry, observed := c.moduleTasks[source], c.moduleTasks[key]
		if responsePartition(entry) != responsePartition(observed) {
			c.mu.Unlock()
			return nil
		}
		bodies = append(bodies, body)
	}
	if c.moduleDeferredDone == nil {
		c.moduleDeferredDone = map[string]bool{}
	}
	c.moduleDeferredDone[source] = true
	c.mu.Unlock()
	results := parse.ParseWebpackDeferred(bodies)
	var out []parse.Chunk
	for i, result := range results {
		if result.Truncated {
			c.noteCompletion("webpack_deferred_limit", 1)
		}
		base, err := url.Parse(urls[i])
		if err != nil {
			continue
		}
		for _, chunk := range result.Chunks {
			if u, ok := c.frontier.Resolve(chunk.Path, base); ok {
				chunk.Path = u.String()
				out = append(out, chunk)
			}
		}
	}
	return out
}
