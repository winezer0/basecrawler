package crawler

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/winezer0/basecrawler/fetcher"
	"github.com/winezer0/basecrawler/internal/routeexec"
	"github.com/winezer0/basecrawler/parse"
)

const (
	maxCachedModuleCount = 512
	maxCachedModuleBytes = 32 << 20
)

// Only successfully downloaded scripts and styles are eligible. This cache neither
// bypasses the fetch budget/scope nor recursively downloads dependencies.
func (c *Crawler) rememberModule(res *fetcher.Response, t task) {
	if !c.opts.RouteExec || res.Truncated || res.StatusCode < 200 || res.StatusCode >= 300 ||
		parse.LooksLikeHTML(res.ContentType, res.Body) ||
		!(parse.LooksLikeJS(res.ContentType, res.URL.Path) || parse.LooksLikeCSS(res.ContentType, res.URL.Path) || isUnlabeledModuleScript(t, res)) {
		return
	}
	c.rememberModuleContent(res.URL.String(), res.Body, t, parse.LooksLikeCSS(res.ContentType, res.URL.Path))
}

// isUnlabeledModuleScript lets explicit ESM import evidence identify a script
// when a development server uses a generic or missing Content-Type. Responses
// that declare HTML, JSON, or CSS remain on their normal parser paths.
func isUnlabeledModuleScript(t task, res *fetcher.Response) bool {
	if res == nil || t.method != "GET" || t.kind != "chunk" || t.evidence != "module-load" ||
		res.Truncated || res.StatusCode < 200 || res.StatusCode >= 300 || parse.LooksLikeJS(res.ContentType, res.URL.Path) {
		return false
	}
	contentType := strings.ToLower(strings.TrimSpace(strings.SplitN(res.ContentType, ";", 2)[0]))
	if contentType != "" && contentType != "text/plain" && contentType != "application/octet-stream" {
		return false
	}
	if len(res.Body) == 0 || parse.LooksLikeHTML("", res.Body) || parse.LooksLikeCSS("", res.URL.Path) || parse.LooksLikeJSON(res.ContentType, res.URL.Path) {
		return false
	}
	trimmed := bytes.TrimSpace(res.Body)
	return !bytes.HasPrefix(trimmed, []byte("{")) && !bytes.HasPrefix(trimmed, []byte("["))
}

func (c *Crawler) rememberModuleBody(key string, body []byte, t task) {
	c.rememberModuleContent(key, body, t, false)
}

func (c *Crawler) rememberModuleContent(key string, body []byte, t task, style bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.moduleBodies == nil {
		c.moduleBodies = map[string][]byte{}
		c.moduleTasks = map[string]task{}
	}
	if _, ok := c.moduleBodies[key]; ok {
		return
	}
	if len(c.moduleBodies) >= maxCachedModuleCount || c.moduleBytes+len(body)+len(t.documentHTML) > maxCachedModuleBytes {
		c.noteCompletion("module_cache_limit", 1)
		return
	}
	c.moduleBytes += len(body) + len(t.documentHTML)
	c.moduleBodies[key] = body
	if style {
		if c.moduleStyles == nil {
			c.moduleStyles = map[string]bool{}
		}
		c.moduleStyles[key] = true
	}
	c.moduleTasks[key] = t
	c.moduleRevision++
	if c.moduleInputRevision == nil {
		c.moduleInputRevision = map[string]uint64{}
	}
	c.moduleInputRevision[key] = c.moduleRevision
}

func (c *Crawler) moduleExecOptions(source string) routeexec.ExecOptions {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.moduleExecutionRevision == nil {
		c.moduleExecutionRevision = map[string]uint64{}
	}
	c.moduleExecutionRevision[source] = c.moduleRevision
	if c.moduleExecutionAttempts == nil {
		c.moduleExecutionAttempts = map[string]uint64{}
	}
	c.moduleExecutionAttempts[source]++
	attempt, inputRevision := c.moduleExecutionAttempts[source], c.moduleRevision

	modules := make(map[string][]byte, len(c.moduleBodies))
	styles := map[string][]byte{}
	for k, body := range c.moduleBodies {
		if c.moduleStyles[k] {
			styles[k] = body
			continue
		}
		modules[k] = body
	}
	options := routeexec.ExecOptions{SourceURL: source, Modules: modules, Stylesheets: styles, MediaEnvironment: c.opts.MediaEnvironment, VirtualTimeWindow: c.opts.RouteExecWindow, MaxVirtualTime: c.opts.RouteExecMaxWindow}
	if c.compileCache == nil {
		c.compileCache = &routeexec.CompileCache{}
	}
	options.CompileCache = c.compileCache
	options.OnRuntimeDiagnostic = func(kind, message string) {
		if (kind == "module_fallback_limit" || kind == "module_fallback_missing" || kind == "execution_timeout") && c.opts.OnError != nil {
			c.opts.OnError(source, fmt.Errorf("%s: attempt=%d input_revision=%d modules=%d %s", kind, attempt, inputRevision, len(modules), message))
		}
	}
	options.StylesheetExcluded = hasCSSSuffix
	if c.moduleWaiting == nil {
		c.moduleWaiting = map[string]map[string]bool{}
	}
	c.moduleWaiting[source] = map[string]bool{}
	if c.moduleDependencyParents == nil {
		c.moduleDependencyParents = map[string]map[string]string{}
	}
	c.moduleDependencyParents[source] = map[string]string{}
	delete(c.modulePendingErrors, source)
	options.OnDependency = func(dependency string) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.moduleWaiting[source][dependency] = true
	}
	options.OnDependencyFrom = func(parent, dependency string) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.moduleDependencyParents[source][dependency] = parent
	}
	if t, ok := c.moduleTasks[source]; ok {
		options.DocumentCookies = t.cookieContext
		cookieRevision := t.cookieRevision
		if t.documentURL != nil && options.DocumentCookies == nil {
			entry := c.moduleTasks[c.moduleDocumentEntries[t.documentURL.String()]]
			options.DocumentCookies = entry.cookieContext
			cookieRevision = entry.cookieRevision
		}
		// Later response cookies can invalidate a stateless document snapshot.
		if cookieRevision != c.cookieRevision {
			options.DocumentCookies = nil
		}
		clockKey := responsePartition(t)
		if clockKey == "\n" {
			clockKey = source
		}
		if c.moduleTimeOrigins == nil {
			c.moduleTimeOrigins = map[string]time.Time{}
		}
		if c.moduleTimeOrigins[clockKey].IsZero() {
			c.moduleTimeOrigins[clockKey] = time.Now()
		}
		options.TimeOrigin = c.moduleTimeOrigins[clockKey]
		options.DocumentHTML = t.documentHTML
		if len(options.DocumentHTML) == 0 && t.documentURL != nil && c.moduleDocumentScripts[t.documentURL.String()][source] {
			options.DocumentHTML = c.moduleTasks[c.moduleDocumentEntries[t.documentURL.String()]].documentHTML
		}
		options.ExploreInteractions = len(options.DocumentHTML) > 0
		if t.documentURL != nil {
			options.DocumentURL = t.documentURL.String()
		}
		if t.documentBase != nil {
			options.DocumentBase = t.documentBase.String()
		}
	}
	c.attachRuntimeResponses(source, &options)
	return options
}

// Resume only new entries or entries whose explicitly missing dependency is now
// cached. Unrelated downloads must not repeatedly execute every cached entry.
func (c *Crawler) replayObservedModules(ctx context.Context) []task {
	c.mu.Lock()
	if c.moduleReplayed == nil {
		c.moduleReplayed = map[string]bool{}
	}
	keys := make([]string, 0, len(c.moduleBodies))
	for k, body := range c.moduleBodies {
		if c.moduleStyles[k] {
			continue
		}
		ready := !c.moduleReplayed[k]
		for dependency := range c.moduleWaiting[k] {
			if _, cached := c.moduleBodies[dependency]; cached && c.moduleInputRevision[dependency] > c.moduleExecutionRevision[k] {
				ready = true
				break
			}
		}
		for dependency := range c.runtimeResponseWaiting[k] {
			if revision, cached := c.runtimeResponseInputRevision(dependency); cached && revision > c.moduleExecutionRevision[k] {
				ready = true
				break
			}
		}
		if ready && (c.modulePageEntries[k] || routeexec.LooksExecutable(body)) {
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
		if c.opts.MaxDepth > 0 && depth > c.opts.MaxDepth && c.opts.MaxResourceDepth <= 0 {
			continue
		}
		c.mu.Lock()
		c.moduleReplayed[keys[i]] = true
		c.mu.Unlock()
		reqs := c.extractRouteGraph(bodies[i], keys[i])
		c.rememberRouteRequestTemplates(reqs, root.url, root.referer)
		reqs = append(reqs, c.expandKnownRouteRequestTemplates()...)
		reqs = c.expandDataContext(reqs, root.url, root.referer)
		for _, req := range reqs {
			parent := root
			c.mu.Lock()
			if origin := c.moduleDependencyParents[keys[i]][req.Raw]; origin != "" {
				if observed, ok := c.moduleTasks[origin]; ok {
					parent = observed
				}
			}
			c.mu.Unlock()
			requestDepth := depth
			resourceDepth := parent.resourceDepth
			resource := c.opts.MaxResourceDepth > 0 && resourceRequest(req)
			if resource {
				requestDepth = parent.depth
				resourceDepth += resourceDepthIncrement(req)
				if resourceDepth > c.opts.MaxResourceDepth {
					c.recordDiscovery(req, root.url, requestDepth, keys[i])
					if !hasCSSSuffix(req.Raw) {
						c.reportConcreteCandidate(req, root.url, requestDepth, keys[i])
					}
					c.noteCompletion("resource_depth_limit", 1)
					c.recordDeferred(req, root.url, requestDepth, keys[i], "resource_depth_limit")
					continue
				}
			} else if c.opts.MaxDepth > 0 && requestDepth > c.opts.MaxDepth {
				c.noteCompletion("depth_boundary", 1)
				c.recordDeferred(req, root.url, requestDepth, keys[i], "depth_limit")
				continue
			}
			tasks := c.toTasks([]parse.Request{req}, root.url, requestDepth, keys[i], root.documentURL != nil || len(root.documentHTML) > 0)
			for j := range tasks {
				tasks[j].documentURL, tasks[j].documentBase = root.documentURL, root.documentBase
				if resource {
					tasks[j].resourceDepth = resourceDepth
				}
			}
			out = append(out, tasks...)
		}
	}
	c.trackPending(out)
	return out
}

// Each round requires newly cached input. All HTTP still passes through the
// existing scheduler, dispatch dedupe and crawl budgets; the VM never fetches.
func (c *Crawler) resumeObservedModules(ctx context.Context) {
	defer c.reportPendingModules()
	const maxRounds = 16
	for round := 0; round < maxRounds && ctx.Err() == nil; round++ {
		c.mu.Lock()
		before := c.moduleRevision
		c.mu.Unlock()
		pending := c.pendingRuntimeResponseTasks()
		pending = append(pending, c.replayObservedModules(ctx)...)
		pending = append(pending, c.pendingRuntimeResponseTasks()...)
		pending = dedupeTasks(pending)
		if len(pending) > 0 {
			c.runResourceLevel(ctx, pending)
		}
		c.mu.Lock()
		changed := c.moduleRevision != before
		c.mu.Unlock()
		if !changed {
			return
		}
		if round == maxRounds-1 {
			// The limit bounds network rounds, not consumption of their responses.
			// Apply the final downloaded input without starting another HTTP wave.
			// Any newly discovered work remains visible as pending work.
			pending = c.replayObservedModules(ctx)
			pending = append(pending, c.pendingRuntimeResponseTasks()...)
			pending = dedupeTasks(pending)
			pending = c.coalesceRuntimeResponseTasks(pending)
			c.trackPending(pending)
			if len(pending) > 0 {
				c.noteCompletion("execution_replay_limit", 1)
				c.markAllPending("execution_replay_limit")
			}
		}
	}
}

func (c *Crawler) reportPendingModules() {
	c.mu.Lock()
	pending := make(map[string]error, len(c.modulePendingErrors))
	var sources []string
	reasons := map[string]string{}
	for source, err := range c.modulePendingErrors {
		missing, ready := []string{}, false
		for dependency := range c.moduleWaiting[source] {
			if _, cached := c.moduleBodies[dependency]; !cached {
				missing = append(missing, "module "+dependency)
			} else if c.moduleInputRevision[dependency] > c.moduleExecutionRevision[source] {
				ready = true
			}
		}
		for dependency := range c.runtimeResponseWaiting[source] {
			if revision, cached := c.runtimeResponseInputRevision(dependency); cached {
				ready = ready || revision > c.moduleExecutionRevision[source]
			} else {
				_, input, _ := strings.Cut(dependency, "\n")
				parts := strings.SplitN(input, " ", 3)
				if len(parts) >= 2 {
					missing = append(missing, parts[0]+" "+parts[1])
				}
			}
		}
		reasons[source] = "execution_dependency_unavailable"
		if ready && len(missing) == 0 {
			reasons[source] = "execution_input_ready_not_replayed"
			err = fmt.Errorf("%w; downloaded input is ready but was not replayed", err)
		} else if len(missing) > 0 {
			sort.Strings(missing)
			if len(missing) > 8 {
				missing = missing[:8]
			}
			for i, value := range missing {
				if len(value) > 2048 {
					missing[i] = value[:2048]
				}
			}
			err = fmt.Errorf("%w; missing inputs: %s", err, strings.Join(missing, ", "))
		}
		pending[source] = err
		sources = append(sources, source)
	}
	c.mu.Unlock()
	sort.Strings(sources)
	for _, source := range sources {
		c.noteCompletion(reasons[source], 1)
		c.emitError(source, pending[source])
	}
}

// releaseCompileCache drops execution-only programs once a one-shot crawl ends.
// Results and completion evidence remain available to callers after release.
func (c *Crawler) releaseCompileCache() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.compileCache = nil
}
