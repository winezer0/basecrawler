package crawler

import (
	"net/url"
	"sort"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/routeexec"
)

// Abort may happen after a response read was registered. Captured requests
// exclude cancelled calls, so stale wait keys must not survive their removal.
func (c *Crawler) rememberRuntimeResponseCalls(source string, requests []base.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.runtimeResponseCandidates == nil {
		c.runtimeResponseCandidates = map[string][]base.Request{}
	}
	c.runtimeResponseCandidates[source] = nil
	active := map[string]bool{}
	partition := responsePartition(c.moduleTasks[source])
	for _, request := range requests {
		if request.Evidence != "executed-request-call" || request.Method != "GET" && request.Method != "HEAD" {
			continue
		}
		u, err := url.Parse(request.Raw)
		if err != nil {
			continue
		}
		u.Fragment = ""
		active[partition+routeexec.ResponseKey(request.Method, u.String(), request.Headers)] = true
		c.runtimeResponseCandidates[source] = append(c.runtimeResponseCandidates[source], request)
	}
	for key := range c.runtimeResponseWaiting[source] {
		if !active[key] {
			delete(c.runtimeResponseWaiting[source], key)
		}
	}
}

func dispatchTaskKey(t task) string {
	if t.responseInput {
		return "\x00response\n" + responsePartition(t) + routeexec.ResponseKey("GET", t.url.String(), t.headers)
	}
	if len(t.headers) == 0 {
		return t.url.String()
	}
	return routeexec.ResponseKey("GET", t.url.String(), t.headers)
}

// The response-input task supersedes an otherwise identical ordinary task.
// Normally dispatch clears both pending identities; a final parse-only wave
// must coalesce them without pretending that either request was sent.
func (c *Crawler) coalesceRuntimeResponseTasks(tasks []task) []task {
	inputs := map[string]bool{}
	for _, t := range tasks {
		if t.responseInput {
			inputs[dispatchTaskKey(t)] = true
		}
	}
	c.completionMu.Lock()
	defer c.completionMu.Unlock()
	out := tasks[:0]
	for _, t := range tasks {
		input := t
		input.responseInput = true
		if !t.responseInput && inputs[dispatchTaskKey(input)] {
			key := pendingTaskIdentity(t)
			if pending, ok := c.pendingRequests[key]; ok && t.documentURL != nil && pending.DocumentURL == t.documentURL.String() {
				delete(c.pendingRequests, key)
			}
			continue
		}
		out = append(out, t)
	}
	return out
}

func (c *Crawler) reserveTaskDispatch(t task) bool {
	if t.url == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	key := dispatchTaskKey(t)
	if _, exists := c.dispatched[key]; exists {
		c.completionMu.Lock()
		delete(c.pendingRequests, pendingTaskIdentity(t))
		c.completionMu.Unlock()
		return false
	}
	input := t
	input.responseInput = true
	inputKey := dispatchTaskKey(input)
	if !t.responseInput {
		if _, exists := c.dispatched[inputKey]; exists {
			c.completionMu.Lock()
			delete(c.pendingRequests, pendingTaskIdentity(t))
			c.completionMu.Unlock()
			return false
		}
	}
	// An ordinary request in this exact response context may have completed
	// while this input task was queued.
	responseKey := responsePartition(t) + routeexec.ResponseKey("GET", t.url.String(), t.headers)
	if _, exists := c.runtimeResponseInputRevision(responseKey); t.responseInput && exists {
		c.completionMu.Lock()
		delete(c.pendingRequests, pendingTaskIdentity(t))
		c.completionMu.Unlock()
		return false
	}
	c.dispatched[key] = struct{}{}
	c.dispatched[inputKey] = struct{}{}
	return true
}

// Recover only live, captured GET calls that need a response in their own
// document context. This does not turn speculative candidates or cancelled
// calls into requests. All work still uses the ordinary scheduler and budgets.
func (c *Crawler) pendingRuntimeResponseTasks() []task {
	c.mu.Lock()
	var pending []task
	for source, requests := range c.runtimeResponseCandidates {
		root, ok := c.moduleTasks[source]
		if !ok || root.documentURL == nil {
			continue
		}
		for _, request := range requests {
			if request.Method != "GET" || request.Evidence != "executed-request-call" || request.Kind == "navigation" {
				continue
			}
			u, allowed := c.frontier.Resolve(request.Raw, root.url)
			if !allowed {
				continue
			}
			key := responsePartition(root) + routeexec.ResponseKey("GET", u.String(), request.Headers)
			if !c.runtimeResponseWaiting[source][key] {
				continue
			}
			if _, cached := c.runtimeResponseInputRevision(key); cached {
				continue
			}
			t := task{url: u, depth: root.depth + 1, referer: source, source: "js-exec:request",
				method: "GET", evidence: "executed-request-call", kind: request.Kind,
				headers: request.Headers, documentURL: root.documentURL, documentBase: root.documentBase, responseInput: true}
			if resourceRequest(request) && c.opts.MaxResourceDepth > 0 {
				t.resourceDepth = root.resourceDepth + resourceDepthIncrement(request)
				if t.resourceDepth > c.opts.MaxResourceDepth {
					continue
				}
				t.depth = root.depth
			} else if c.opts.MaxDepth > 0 && t.depth > c.opts.MaxDepth {
				continue
			}
			if _, sent := c.dispatched[dispatchTaskKey(t)]; !sent {
				pending = append(pending, t)
			}
		}
	}
	c.mu.Unlock()
	sort.Slice(pending, func(i, j int) bool { return dispatchTaskKey(pending[i]) < dispatchTaskKey(pending[j]) })
	return dedupeTasks(pending)
}
