package crawler

import (
	"github.com/winezer0/basecrawler/base"
	"net/url"
	"strings"
)

func (c *Crawler) esmPageRequestTasks(requests []base.Request, resolutionBase, document, documentBase *url.URL, depth int) []task {
	if resolutionBase == nil || document == nil {
		return nil
	}
	var tasks []task
	for _, request := range requests {
		if request.Kind != "chunk" && request.Source != "script" && request.Evidence != "module-load" {
			continue
		}
		ref, err := url.Parse(request.Raw)
		if err != nil {
			continue
		}
		tasks = append(tasks, task{url: resolutionBase.ResolveReference(ref), kind: "chunk", depth: depth, documentURL: document, documentBase: documentBase})
	}
	return c.esmPageContextTasks(tasks)
}

// Contexts are observed at discovery time, before URL-only fetch deduplication.
// Bodies and export summaries remain shared; page HTML is never retained here.
func (c *Crawler) rememberESMContext(state *esmConstantState, key string, original task) {
	if state.contexts == nil {
		state.contexts = map[string]map[string]task{}
	}
	if len(key) > 4096 {
		return
	}
	page, base := "", ""
	if original.documentURL != nil {
		page = original.documentURL.String()
	}
	if original.documentBase != nil {
		base = original.documentBase.String()
	}
	if len(page)+len(base) > 8192 {
		c.noteCompletion("esm_constant_context_budget", 1)
		return
	}
	identity := page + "\x00" + base
	if state.contexts[key] == nil {
		if len(state.contexts) >= 128 {
			c.noteCompletion("esm_constant_context_budget", 1)
			return
		}
		state.contexts[key] = map[string]task{}
	}
	contexts := state.contexts[key]
	if existing, ok := contexts[identity]; ok {
		if existing.depth <= original.depth {
			return
		}
	} else if len(contexts) >= 8 {
		c.noteCompletion("esm_constant_context_budget", 1)
		return
	}
	contexts[identity] = task{depth: original.depth, documentURL: original.documentURL, documentBase: original.documentBase}
	if module := state.modules[key]; module != nil {
		delete(module.contexts, identity)
	}
}

func (c *Crawler) esmPageContextTasks(tasks []task) []task {
	if !c.opts.ExtractJS || len(engineChain(c.opts.JSEngine)) == 0 {
		return nil
	}
	c.mu.Lock()
	if c.esmConstants == nil {
		c.esmConstants = &esmConstantState{modules: map[string]*esmConstantModule{}, contexts: map[string]map[string]task{}}
	}
	state := c.esmConstants
	c.mu.Unlock()
	state.mu.Lock()
	defer state.mu.Unlock()
	for _, t := range tasks {
		if t.url == nil || t.documentURL == nil {
			continue
		}
		path := strings.ToLower(t.url.Path)
		if t.kind == "chunk" || strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".mjs") {
			c.rememberESMContext(state, t.url.String(), t)
		}
	}
	return c.resolveESMContextTasks(state)
}
