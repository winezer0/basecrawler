package crawler

import (
	"sort"
	"strings"
)

// Each wave reserves three of five slots for observed navigation and two for
// dependencies. RSC gets one navigation slot when present. Explicit framework
// hydration routes receive bounded slots in each wave; noisy candidates
// remain a fallback. Page depth is ordered independently of resource depth.
func (c *Crawler) fairFrontier(in []task) []task {
	return c.fairFrontierWithHydrationSlots(in, 2)
}

func (c *Crawler) fairFrontierWithHydrationSlots(in []task, hydrationSlots int) []task {
	var calls, resources, pages, protocols, hydration, deferred, contexts []task
	for _, t := range in {
		switch {
		case prioritizedJSGETRequest(t):
			// An explicit GET call is direct network evidence. Keep it in its own
			// lane so resource, protocol, and navigation balancing cannot starve it.
			calls = append(calls, t)
		case t.source == "sourcemap:generated":
			contexts = append(contexts, t)
		case t.kind == "rsc":
			protocols = append(protocols, t)
		case t.source == "llms.txt" && !t.boost:
			// llms.txt is an explicit content index. Run its URLs after observed
			// anchors, but before framework payloads and inferred manifest routes.
			pages = append(pages, t)
		case t.deferPage:
			if deferredRouteTask(t) && !strings.HasSuffix(t.source, ":relative") {
				hydration = append(hydration, t)
			} else {
				deferred = append(deferred, t)
			}
		case t.source == "route:next-build-manifest" && !t.boost:
			// Manifest hints are retained, but observed navigation and content
			// indexes provide stronger evidence for scarce fetch slots.
			deferred = append(deferred, t)
		case !resourceTask(t) && (t.source == "comment" || strings.HasPrefix(t.source, "js-ast:") && t.method == ""):
			// A statically known string is not evidence of a network operation.
			// Keep the candidate and eventually fetch it, but do not let event
			// names/symbols/regex fragments crowd out explicit navigation.
			deferred = append(deferred, t)
		case resourceTask(t):
			resources = append(resources, t)
		default:
			pages = append(pages, t)
		}
	}
	// When both the observed-page and framework-data frontiers are broad,
	// cap early hydration work at two tasks. A proportional reservation can
	// consume too much of a bounded crawl before explicit page URLs run.
	if hydrationSlots > 2 && len(pages) >= 32 && len(hydration) >= 32 {
		hydrationSlots = 2
	}
	order := func(lane []task) []task {
		if c.opts.StableHostQuota {
			lane = interleaveHosts(lane)
		}
		lane = interleavePathBranches(lane, 0)
		sort.SliceStable(lane, func(i, j int) bool { return lane[i].depth < lane[j].depth })
		return lane
	}
	calls, pages, resources, protocols, hydration, deferred = order(calls), order(pages), order(resources), order(protocols), order(hydration), order(deferred)
	sort.SliceStable(protocols, func(i, j int) bool {
		if protocols[i].depth != protocols[j].depth {
			return protocols[i].depth < protocols[j].depth
		}
		// A segment request is derived from an observed route tree and names an
		// exact page payload. Prefer it to another broad link-prefetch tree at
		// the same depth so a large _tree frontier cannot delay page segments.
		iSegment := protocols[i].source == "next-rsc:segment"
		jSegment := protocols[j].source == "next-rsc:segment"
		if iSegment != jSegment {
			return iSegment
		}
		// App Router pages contain global navigation as well as their own
		// content navigation. Prefer the current document's subtree before
		// spending its prefetch budget on unrelated sections.
		affinity := func(t task) bool {
			path := strings.TrimRight(t.headers["Next-Url"], "/")
			return path != "" && (t.url.Path == path || strings.HasPrefix(t.url.Path, path+"/"))
		}
		iLocal, jLocal := affinity(protocols[i]), affinity(protocols[j])
		if iLocal != jLocal {
			return iLocal
		}
		// Learn server route contracts before fetching their page payloads.
		iTree := protocols[i].headers["Next-Router-Segment-Prefetch"] == "/_tree"
		jTree := protocols[j].headers["Next-Router-Segment-Prefetch"] == "/_tree"
		if iTree != jTree {
			return iTree
		}
		return lessServedBranchCounts(protocols[i], protocols[j], c.protocolBranches)
	})
	sort.SliceStable(pages, func(i, j int) bool {
		if pages[i].boost != pages[j].boost {
			return pages[i].boost
		}
		// Explicit HTML navigation is stronger evidence than a route guessed
		// from a bundle. Under a tight URL budget inspect observed links first.
		iAnchor, jAnchor := pages[i].source == "a", pages[j].source == "a"
		if iAnchor != jAnchor {
			return iAnchor
		}
		iIndex, jIndex := curatedPageIndex(pages[i]), curatedPageIndex(pages[j])
		if iIndex != jIndex {
			return iIndex
		}
		if pages[i].relativeEndpoint != pages[j].relativeEndpoint {
			return pages[i].relativeEndpoint
		}
		return c.lessServedBranch(pages[i], pages[j])
	})
	pages = interleaveCuratedPageIndexes(pages)
	// Keep route-bearing HTML/JS dependencies ahead of stylesheets. Within the
	// dependency lane, visit shallower modules first so an application component
	// is not crowded out by a broad transitive framework/runtime graph.
	sort.SliceStable(resources, func(i, j int) bool {
		iRank, jRank := resourceLaneRank(resources[i]), resourceLaneRank(resources[j])
		if iRank != jRank {
			return iRank < jRank
		}
		return resources[i].resourceDepth < resources[j].resourceDepth
	})
	// Keep breadth-first preference, but reserve one in four page slots for
	// the next observed layer. Otherwise a large global navigation menu prevents
	// every content page behind its hubs from being inspected under a URL budget.
	if len(pages) > 1 {
		minDepth := pages[0].depth
		for _, t := range pages {
			if t.depth < minDepth {
				minDepth = t.depth
			}
		}
		var shallow, deeper []task
		for _, t := range pages {
			if t.depth == minDepth {
				shallow = append(shallow, t)
			} else {
				deeper = append(deeper, t)
			}
		}
		pages = nil
		phase := c.schedulePages
		for len(shallow) > 0 || len(deeper) > 0 {
			if len(deeper) > 0 && (phase%4 == 3 || len(shallow) == 0) {
				pages = append(pages, deeper[0])
				deeper = deeper[1:]
			} else {
				pages = append(pages, shallow[0])
				shallow = shallow[1:]
			}
			phase++
		}
	}
	pages = reserveRelativeEndpointSlots(pages, c.schedulePages)
	out := make([]task, 0, len(in))
	hasMediaResources, hasHTMLDependency := false, false
	for _, dependency := range resources {
		hasMediaResources = hasMediaResources || mediaResourceTask(dependency)
		hasHTMLDependency = hasHTMLDependency || dependency.kind == "resource"
	}
	r, p, q, h, call := 0, 0, 0, 0, 0
	alternativePhase := c.scheduleAlternatives
	slotsPending := hydrationSlots
	if slotsPending > len(hydration) {
		slotsPending = len(hydration)
	}
	for call < len(calls) || r < len(resources) || p < len(pages) || q < len(protocols) || slotsPending > 0 {
		resourceSlots := 2
		pageSlots := 3
		// HTML imports can expose routes, scripts, and nested components, so
		// finish small dependency graphs early. Media assets have little route
		// yield; when they coexist with a broad page frontier, keep one resource
		// slot and spend the rest on observed pages.
		if hasMediaResources && len(pages)+len(hydration) >= 8 {
			resourceSlots = 1
			pageSlots = 4
		} else if hasHTMLDependency {
			if len(pages)+len(hydration) >= 8 {
				resourceSlots = 1
				pageSlots = 4
			} else {
				resourceSlots = 4
				pageSlots = 1
			}
		}
		if call < len(calls) {
			// Explicit calls keep priority, but may not consume an entire wave.
			// One resource and one page slot keep new application bootstraps moving.
			callSlots := 3
			// Once concrete HTML script entries are drained, speculative resource
			// graphs get fewer slots. Persist the resource/page rotation across waves.
			entryPending := r < len(resources) && firstPartyScriptEntry(resources[r])
			if !entryPending && q >= len(protocols) && slotsPending == 0 {
				callSlots = 4
			}
			for n := 0; n < callSlots && call < len(calls); n++ {
				out = append(out, calls[call])
				call++
			}
			resourceSlots, pageSlots = 1, 1
			if p >= len(pages) && q >= len(protocols) && slotsPending == 0 {
				resourceSlots, pageSlots = 2, 0
			} else if r >= len(resources) && q >= len(protocols) && slotsPending == 0 {
				resourceSlots, pageSlots = 0, 2
			}
			if callSlots == 4 {
				resourceSlots, pageSlots = 1, 0
				if p < len(pages) && (r >= len(resources) || alternativePhase%3 == 2) {
					resourceSlots, pageSlots = 0, 1
				}
			}
		}
		if len(contexts) > 0 {
			out = append(out, contexts...)
			contexts = nil
		}
		if q < len(protocols) {
			if resourceSlots > 2 {
				resourceSlots--
			} else {
				pageSlots--
			}
		}
		includeHydration := 0
		for slotsPending > 0 && h+includeHydration < len(hydration) {
			switch {
			case p < len(pages) && pageSlots > 0:
				pageSlots--
			case r < len(resources) && resourceSlots > 0:
				resourceSlots--
			case q < len(protocols):
				slotsPending = 0
				continue
			}
			includeHydration++
			slotsPending--
		}
		for i := 0; i < resourceSlots && r < len(resources); i++ {
			out = append(out, resources[r])
			r++
			alternativePhase++
		}
		for i := 0; i < pageSlots && p < len(pages); i++ {
			out = append(out, pages[p])
			p++
			alternativePhase++
		}
		if q < len(protocols) {
			out = append(out, protocols[q])
			q++
		}
		for i := 0; i < includeHydration; i++ {
			out = append(out, hydration[h])
			h++
		}
	}
	out = append(out, contexts...)
	out = append(out, hydration[h:]...)
	out = append(out, deferred...)
	return interleaveRSCPageSegments(c.prioritizeUnresolvedFlightTrees(out))
}

// interleaveRSCPageSegments reserves one of every five dispatch slots for an
// exact App Router page payload derived from an observed route tree. This keeps
// segment requests moving even when a large explicit-JS or broad _tree frontier
// would otherwise occupy the front of the queue.
func interleaveRSCPageSegments(in []task) []task {
	var segments, others []task
	for _, t := range in {
		if isRSCPageSegment(t) {
			segments = append(segments, t)
		} else {
			others = append(others, t)
		}
	}
	if len(segments) == 0 {
		return in
	}

	out := make([]task, 0, len(in))
	segmentIndex, otherIndex := 0, 0
	for segmentIndex < len(segments) {
		out = append(out, segments[segmentIndex])
		segmentIndex++
		end := otherIndex + 4
		if end > len(others) {
			end = len(others)
		}
		out = append(out, others[otherIndex:end]...)
		otherIndex = end
	}
	return append(out, others[otherIndex:]...)
}

// prioritizeRSCPageSegments puts exact page payloads derived from an observed
// route tree ahead of the broad frontier. The regular fair scheduler still
// interleaves these tasks; once a tree has produced concrete continuations,
// delaying those requests behind unrelated pages recreates the queue gap.
func prioritizeRSCPageSegments(in []task) []task {
	var segments, others []task
	for _, t := range in {
		if isRSCPageSegment(t) {
			segments = append(segments, t)
		} else {
			others = append(others, t)
		}
	}
	return append(segments, others...)
}

func isRSCPageSegment(t task) bool {
	return t.kind == "rsc" && t.source == "next-rsc:segment"
}

func curatedPageIndex(t task) bool {
	return !t.boost && (t.source == "llms.txt" || t.source == "sitemap")
}

// interleaveCuratedPageIndexes prevents a large llms.txt or sitemap frontier
// from consuming every curated-index slot before the other source can run.
// Both sources are explicit site-maintained indexes, so alternate them while
// retaining the scheduler's ordering for anchors and ordinary pages.
func interleaveCuratedPageIndexes(in []task) []task {
	var llms, sitemap []task
	first := ""
	for _, t := range in {
		if !curatedPageIndex(t) {
			continue
		}
		if first == "" {
			first = t.source
		}
		if t.source == "llms.txt" {
			llms = append(llms, t)
		} else {
			sitemap = append(sitemap, t)
		}
	}
	if len(llms) == 0 || len(sitemap) == 0 {
		return in
	}

	ordered := make([]task, 0, len(llms)+len(sitemap))
	for len(llms) > 0 || len(sitemap) > 0 {
		if (first == "llms.txt" && len(llms) > 0) || len(sitemap) == 0 {
			ordered = append(ordered, llms[0])
			llms = llms[1:]
			first = "sitemap"
			continue
		}
		ordered = append(ordered, sitemap[0])
		sitemap = sitemap[1:]
		first = "llms.txt"
	}

	next := 0
	out := append([]task(nil), in...)
	for i, t := range out {
		if curatedPageIndex(t) {
			out[i] = ordered[next]
			next++
		}
	}
	return out
}

const relativeEndpointPageInterval = 2

// reserveRelativeEndpointSlots lets contextual relative routes make progress
// through a large anchor frontier without outranking the first observed links.
// It applies only when anchors are numerous enough to starve the route lane.
func reserveRelativeEndpointSlots(in []task, phase int) []task {
	var anchors, relative, ordinary []task
	for _, t := range in {
		switch {
		case t.relativeEndpoint:
			relative = append(relative, t)
		case t.source == "a":
			anchors = append(anchors, t)
		default:
			ordinary = append(ordinary, t)
		}
	}
	if len(relative) == 0 || len(anchors) < (relativeEndpointPageInterval+1)/2 || len(in) < relativeEndpointPageInterval {
		return in
	}

	out := make([]task, 0, len(in))
	for len(anchors)+len(relative)+len(ordinary) > 0 {
		switch {
		case len(relative) > 0 && phase%relativeEndpointPageInterval == relativeEndpointPageInterval-1:
			out = append(out, relative[0])
			relative = relative[1:]
		case len(anchors) > 0:
			out = append(out, anchors[0])
			anchors = anchors[1:]
		case len(ordinary) > 0:
			out = append(out, ordinary[0])
			ordinary = ordinary[1:]
		default:
			out = append(out, relative[0])
			relative = relative[1:]
		}
		phase++
	}
	return out
}

func deferredRouteTask(t task) bool {
	return strings.HasPrefix(t.source, "inline-json:") ||
		t.source == "next-data:route" || strings.HasPrefix(t.source, "svelte-data:")
}

func prioritizedJSGETRequest(t task) bool {
	return observedJSGETRequest(t) && (t.confidence == "certain" || t.source == "js-context:enum-request")
}

func branchKeys(t task) []string {
	if t.url == nil {
		return nil
	}
	parts := strings.Split(strings.Trim(t.url.Path, "/"), "/")
	key := t.url.Host
	keys := []string{key}
	for i, part := range parts {
		if i >= 4 {
			break
		}
		key += "/" + part
		keys = append(keys, key)
	}
	return keys
}

func resourceLaneRank(t task) int {
	path := ""
	if t.url != nil {
		path = strings.ToLower(t.url.Path)
	}
	switch {
	case firstPartyScriptEntry(t):
		return 0 // observed first-party scripts are the entry points for static analysis
	case t.kind == "resource" && strings.HasSuffix(path, ".html"):
		return 1 // imported HTML can expose routes, scripts, and nested components
	case strings.HasSuffix(path, ".css"):
		return 3 // stylesheets usually reveal static assets rather than pages
	case mediaResourceTask(t):
		return 4 // media assets do not reveal navigation routes
	default:
		return 2 // recursively discovered scripts and other route-bearing dependencies
	}
}

func firstPartyScriptEntry(t task) bool {
	return t.source == "script" && t.attribute == "src" && t.url != nil && t.documentURL != nil &&
		strings.EqualFold(t.url.Host, t.documentURL.Host)
}

func (c *Crawler) lessServedBranch(a, b task) bool {
	return lessServedBranchCounts(a, b, c.scheduleBranches)
}

func lessServedBranchCounts(a, b task, counts map[string]int) bool {
	aa, bb := branchKeys(a), branchKeys(b)
	for i := 0; i < 5; i++ {
		ac, bc := 0, 0
		if i < len(aa) {
			ac = counts[aa[i]]
		}
		if i < len(bb) {
			bc = counts[bb[i]]
		}
		if ac != bc {
			return ac < bc
		}
	}
	return false
}

func (c *Crawler) rememberSchedule(tasks []task) {
	if c.scheduleBranches == nil {
		c.scheduleBranches = map[string]int{}
	}
	for _, t := range tasks {
		if !observedJSGETRequest(t) && t.kind != "rsc" && !t.deferPage && t.source != "sourcemap:generated" {
			c.scheduleAlternatives++
		}
		if t.kind == "rsc" {
			if c.protocolBranches == nil {
				c.protocolBranches = map[string]int{}
			}
			for _, key := range branchKeys(t) {
				c.protocolBranches[key]++
			}
			continue
		}
		if resourceTask(t) || t.kind == "rsc" || t.deferPage || t.source == "sourcemap:generated" || observedJSGETRequest(t) {
			continue
		}
		c.schedulePages++
		for _, key := range branchKeys(t) {
			c.scheduleBranches[key]++
		}
	}
}
