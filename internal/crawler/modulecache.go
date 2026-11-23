package crawler

import (
	"context"
	"sort"

	"github.com/winezer0/basecrawler/fetcher"
	"github.com/winezer0/basecrawler/internal/routeexec"
	"github.com/winezer0/basecrawler/parse"
)

const (
	maxCachedModuleCount = 512
	maxCachedModuleBytes = 32 << 20
)

// Only successfully downloaded scripts are eligible. This cache neither
// bypasses the fetch budget/scope nor recursively downloads dependencies.
func (c *Crawler) rememberModule(res *fetcher.Response, t task) {
	if !c.opts.RouteExec || res.Truncated || res.StatusCode < 200 || res.StatusCode >= 300 || !parse.LooksLikeJS(res.ContentType, res.URL.Path) {
		return
	}
	c.rememberModuleBody(res.URL.String(), res.Body, t)
}

func (c *Crawler) rememberModuleBody(key string, body []byte, t task) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.moduleBodies == nil {
		c.moduleBodies = map[string][]byte{}
		c.moduleTasks = map[string]task{}
	}
	if _, ok := c.moduleBodies[key]; ok {
		return
	}
	if len(c.moduleBodies) >= maxCachedModuleCount || c.moduleBytes+len(body) > maxCachedModuleBytes {
		c.noteCompletion("module_cache_limit", 1)
		return
	}
	c.moduleBytes += len(body)
	c.moduleBodies[key] = body
	c.moduleTasks[key] = t
}

func (c *Crawler) moduleExecOptions(source string) routeexec.ExecOptions {
	c.mu.Lock()
	defer c.mu.Unlock()
	modules := make(map[string][]byte, len(c.moduleBodies))
	for k, body := range c.moduleBodies {
		modules[k] = body
	}
	options := routeexec.ExecOptions{SourceURL: source, Modules: modules}
	if t, ok := c.moduleTasks[source]; ok {
		if t.documentURL != nil {
			options.DocumentURL = t.documentURL.String()
		}
		if t.documentBase != nil {
			options.DocumentBase = t.documentBase.String()
		}
	}
	return options
}

// One bounded second pass lets an entry use dependencies discovered after it.
// Routes are still subject to the original depth, URL and dispatch limits.
func (c *Crawler) replayObservedModules(ctx context.Context) []task {
	c.mu.Lock()
	keys := make([]string, 0, len(c.moduleBodies))
	for k, body := range c.moduleBodies {
		if routeexec.LooksExecutable(body) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var bodies [][]byte
	var roots []task
	for _, k := range keys {
		bodies = append(bodies, c.moduleBodies[k])
		roots = append(roots, c.moduleTasks[k])
	}
	c.mu.Unlock()
	var out []task
	for i, root := range roots {
		if ctx.Err() != nil {
			break
		}
		depth := root.depth + 1
		if c.opts.MaxDepth > 0 && depth > c.opts.MaxDepth {
			continue
		}
		reqs := c.extractRouteGraph(bodies[i], keys[i])
		out = append(out, c.toTasks(reqs, root.url, depth, keys[i])...)
	}
	c.trackPending(out)
	return out
}
