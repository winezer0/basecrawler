package crawler

import (
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/fetcher"
	parse2 "github.com/winezer0/basecrawler/parse"
)

type flightContext struct {
	observed          []base.Request
	routes            []parse2.FlightRoute
	seen              map[string]bool
	issued            map[string]bool
	treePrioritized   bool
	treePriorityRoute int
}

// prioritizeUnresolvedFlightTrees promotes one _tree request per Next-Url
// context initially, then promotes another only after a response adds routes.
// Its response can reveal exact page-segment requests, so a broad link frontier
// must not delay route-contract discovery until the next depth.
func (c *Crawler) prioritizeUnresolvedFlightTrees(in []task) []task {
	var trees, others []task
	promoteByContext := map[string]bool{}
	knownContext := map[string]bool{}
	prioritizedContext := map[string]bool{}
	for _, t := range in {
		if t.kind != "rsc" || t.source != "next-rsc:prefetch" || t.headers["Next-Router-Segment-Prefetch"] != "/_tree" || t.url == nil {
			others = append(others, t)
			continue
		}
		key := t.url.Scheme + "://" + t.url.Host + "\n" + t.headers["Next-Url"]
		if !knownContext[key] {
			c.mu.Lock()
			if c.flightContexts == nil {
				c.flightContexts = map[string]*flightContext{}
			}
			context := c.flightContexts[key]
			if context == nil && len(c.flightContexts) < 32 {
				context = &flightContext{seen: map[string]bool{}, issued: map[string]bool{}}
				c.flightContexts[key] = context
			}
			if context != nil {
				routeCount := len(context.routes)
				promoteByContext[key] = !context.treePrioritized || routeCount > context.treePriorityRoute
				if promoteByContext[key] {
					context.treePrioritized = true
					context.treePriorityRoute = routeCount
				}
			}
			c.mu.Unlock()
			knownContext[key] = true
		}
		if promoteByContext[key] && !prioritizedContext[key] {
			trees = append(trees, t)
			prioritizedContext[key] = true
		} else {
			others = append(others, t)
		}
	}
	if len(trees) == 0 {
		return in
	}

	out := make([]task, 0, len(in))
	treeIndex, otherIndex := 0, 0
	for treeIndex < len(trees) {
		out = append(out, trees[treeIndex])
		treeIndex++
		end := otherIndex + 20
		if end > len(others) {
			end = len(others)
		}
		out = append(out, others[otherIndex:end]...)
		otherIndex = end
	}
	return append(out, others[otherIndex:]...)
}

func (c *Crawler) captureFlightContext(reqs []base.Request, res *fetcher.Response, t task) []base.Request {
	origin := res.URL.Scheme + "://" + res.URL.Host
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.flightContexts == nil {
		c.flightContexts = map[string]*flightContext{}
	}
	contextFor := func(nextURL string) *flightContext {
		key := origin + "\n" + nextURL
		context := c.flightContexts[key]
		if context == nil && len(c.flightContexts) < 32 {
			context = &flightContext{seen: map[string]bool{}, issued: map[string]bool{}}
			c.flightContexts[key] = context
		}
		return context
	}
	for _, r := range reqs {
		if r.Source != "next-rsc:prefetch" || r.Headers["Next-Router-Segment-Prefetch"] != "/_tree" {
			continue
		}
		context := contextFor(r.Headers["Next-Url"])
		if context != nil && len(context.observed) < 1024 && !context.seen[r.Raw] {
			context.seen[r.Raw] = true
			context.observed = append(context.observed, r)
		}
	}
	if t.kind == "rsc" && t.headers["Next-Router-Segment-Prefetch"] == "/_tree" && res.StatusCode == 200 && !res.Truncated && strings.Contains(strings.ToLower(res.ContentType), "text/x-component") {
		if context := contextFor(t.headers["Next-Url"]); context != nil {
			for _, route := range parse2.NextFlightRoutes(res.Body) {
				found := false
				for _, existing := range context.routes {
					if existing.Segment == route.Segment {
						found = true
						break
					}
				}
				if !found && len(context.routes) < 32 {
					context.routes = append(context.routes, route)
					c.flightRouteRevision++
				}
			}
		}
	}
	// Stable discovery order: map iteration must not change the budget winner.
	keys := []string{origin + "\n" + res.URL.EscapedPath(), origin + "\n" + t.headers["Next-Url"]}
	seenKey := map[string]bool{}
	for _, key := range keys {
		if seenKey[key] {
			continue
		}
		seenKey[key] = true
		context := c.flightContexts[key]
		if context == nil {
			continue
		}
		for _, request := range parse2.NextFlightSegmentRequests(context.routes, context.observed) {
			if !context.issued[request.Raw] && len(context.issued) < 1024 {
				context.issued[request.Raw] = true
				reqs = append(reqs, request)
			}
		}
	}
	return reqs
}
