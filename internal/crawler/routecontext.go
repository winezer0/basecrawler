package crawler

import (
	"net/url"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/fetcher"
)

const (
	maxObservedRouteContexts           = 4096
	maxObservedRouteRequestTemplates   = 2048
	maxObservedRequestPeersPerTemplate = 16
	maxObservedRouteRequestPeers       = 1024
)

type routeRequestTemplate struct {
	request  base.Request
	resource *url.URL
	referer  string
	peers    []base.Request
}

// rememberRouteContext stores actual page URLs used to resolve request templates.
// Guessed route expansions are excluded by the caller.
func (c *Crawler) rememberRouteContext(u *url.URL) {
	if u == nil || u.Host == "" || (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) {
		return
	}
	key := strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + u.EscapedPath()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.routeContexts) >= maxObservedRouteContexts {
		return
	}
	for _, existing := range c.routeContexts {
		if existing != nil && strings.ToLower(existing.Scheme)+"://"+strings.ToLower(existing.Host)+existing.EscapedPath() == key {
			return
		}
	}
	copyURL := *u
	c.routeContexts = append(c.routeContexts, &copyURL)
}

func (c *Crawler) rememberRouteRequestTemplates(reqs []base.Request, resource *url.URL, referer string) {
	if resource == nil {
		return
	}
	var peers []base.Request
	for _, request := range reqs {
		if !observedRequestPath(request) {
			continue
		}
		u, err := url.Parse(request.Raw)
		if err != nil {
			continue
		}
		u = resource.ResolveReference(u)
		if u.Host == "" || (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) {
			continue
		}
		copyRequest := request
		copyRequest.Raw = u.String()
		peers = append(peers, copyRequest)
	}
	var pending []routeRequestTemplate
	for _, request := range reqs {
		if request.Confidence != "template" || request.Evidence != "request-call" || len(request.Raw) > 8192 ||
			strings.Count(request.Raw, "EXPR") == 0 || strings.Count(request.Raw, "EXPR") > 4 {
			continue
		}
		resourceCopy := *resource
		pending = append(pending, routeRequestTemplate{request: request, resource: &resourceCopy, referer: referer})
	}
	if len(pending) == 0 && len(peers) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.routeRequestTemplateSet == nil {
		c.routeRequestTemplateSet = make(map[string]int)
	}
	rememberObservedRequestPeers(&c.routeRequestPeers, peers)
	for index := range c.routeRequestTemplates {
		mergeObservedRouteRequestPeers(&c.routeRequestTemplates[index], peers)
	}
	for _, template := range pending {
		key := template.resource.String() + "\x00" + template.request.Method + "\x00" + template.request.Raw
		if index, exists := c.routeRequestTemplateSet[key]; exists {
			stored := &c.routeRequestTemplates[index]
			mergeObservedRouteRequestPeers(stored, peers)
			continue
		}
		if len(c.routeRequestTemplates) >= maxObservedRouteRequestTemplates {
			return
		}
		c.routeRequestTemplateSet[key] = len(c.routeRequestTemplates)
		c.routeRequestTemplates = append(c.routeRequestTemplates, template)
		mergeObservedRouteRequestPeers(&c.routeRequestTemplates[len(c.routeRequestTemplates)-1], c.routeRequestPeers)
		mergeObservedRouteRequestPeers(&c.routeRequestTemplates[len(c.routeRequestTemplates)-1], peers)
	}
}

func rememberObservedRequestPeers(existing *[]base.Request, peers []base.Request) {
	if existing == nil || len(*existing) >= maxObservedRouteRequestPeers {
		return
	}
	seen := make(map[string]struct{}, len(*existing))
	for _, peer := range *existing {
		seen[strings.ToUpper(peer.Method)+"\x00"+peer.Raw] = struct{}{}
	}
	for _, peer := range peers {
		if !observedRequestPath(peer) {
			continue
		}
		key := strings.ToUpper(peer.Method) + "\x00" + peer.Raw
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		*existing = append(*existing, base.Request{
			Raw:      peer.Raw,
			Method:   peer.Method,
			Source:   peer.Source,
			Evidence: peer.Evidence,
		})
		if len(*existing) >= maxObservedRouteRequestPeers {
			return
		}
	}
}

func (c *Crawler) rememberObservedRouteRequest(t task, response *fetcher.Response) []base.Request {
	if t.url == nil || response == nil || response.URL == nil || !(strings.HasSuffix(t.source, ":request") || t.evidence == "request-call" || t.evidence == "executed-request-call") {
		return nil
	}
	status := response.StatusCode
	if !(status >= 200 && status < 400 || status == 401 || status == 403 || status == 405) {
		return nil
	}
	method := t.method
	if method == "" {
		method = "GET"
	}
	peer := base.Request{Raw: response.URL.String(), Method: method, Source: "js:observed-response", Evidence: "request-call"}
	c.rememberRouteRequestTemplates([]base.Request{peer}, response.URL, t.referer)
	return c.expandKnownRouteRequestTemplates()
}

func mergeObservedRouteRequestPeers(template *routeRequestTemplate, peers []base.Request) {
	if template == nil || template.resource == nil || len(template.peers) >= maxObservedRequestPeersPerTemplate {
		return
	}
	templateURL, err := url.Parse(template.request.Raw)
	if err != nil {
		return
	}
	templateURL = template.resource.ResolveReference(templateURL)
	templateParts := strings.Split(templateURL.Path, "/")
	firstSlot := -1
	for i, part := range templateParts {
		if part == "EXPR" {
			firstSlot = i
			break
		}
	}
	if firstSlot < 0 {
		return
	}
	seen := make(map[string]struct{}, len(template.peers))
	for _, peer := range template.peers {
		seen[peer.Method+"\x00"+peer.Raw] = struct{}{}
	}
	for _, peer := range peers {
		peerURL, err := url.Parse(peer.Raw)
		if err != nil || !strings.EqualFold(peerURL.Scheme, templateURL.Scheme) || !strings.EqualFold(peerURL.Host, templateURL.Host) {
			continue
		}
		peerParts := strings.Split(peerURL.Path, "/")
		if firstSlot >= len(peerParts) {
			continue
		}
		matches := true
		for i := 0; i < firstSlot; i++ {
			if templateParts[i] != peerParts[i] {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		key := peer.Method + "\x00" + peer.Raw
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		template.peers = append(template.peers, peer)
		if len(template.peers) >= maxObservedRequestPeersPerTemplate {
			return
		}
	}
}

func (c *Crawler) expandKnownRouteRequestTemplates() []base.Request {
	c.mu.Lock()
	templates := append([]routeRequestTemplate(nil), c.routeRequestTemplates...)
	c.mu.Unlock()
	var expanded []base.Request
	for _, template := range templates {
		requests := make([]base.Request, 0, len(template.peers)+1)
		requests = append(requests, template.request)
		requests = append(requests, template.peers...)
		resolved := c.expandDataContext(requests, template.resource, template.referer)
		if len(resolved) > len(requests) {
			expanded = append(expanded, resolved[len(requests):]...)
		}
	}
	return expanded
}

// expandDataContext binds a request-path placeholder to one unambiguous page
// segment with the same literal anchor. It never invents values: expansion only
// uses URLs already fetched as HTML or provided as crawl seeds.
func (c *Crawler) expandDataContext(reqs []base.Request, resource *url.URL, referer string) []base.Request {
	// Binding observed values is evidence analysis, not placeholder probing.
	// RouteExpand only controls speculative navigation in the scheduler.
	if resource == nil {
		return reqs
	}
	c.mu.Lock()
	contexts := append([]*url.URL(nil), c.routeContexts...)
	document := c.moduleTasks[resource.String()].documentURL
	c.mu.Unlock()
	if u, err := url.Parse(referer); err == nil && u.Host == resource.Host {
		contexts = append(contexts, u)
	}
	var added []base.Request
	for _, r := range reqs {
		requestPath := r.Evidence == "request-call"
		if r.Confidence != "template" || (r.Method != "" && r.Method != "GET" && !requestPath) {
			continue
		}
		u, err := url.Parse(r.Raw)
		if err != nil {
			continue
		}
		u = resource.ResolveReference(u)
		dataPath := strings.HasSuffix(strings.ToLower(u.Path), ".json")
		if (!requestPath && u.Host != resource.Host) || (!dataPath && !requestPath) || u.RawQuery != "" {
			continue
		}
		parts := strings.Split(u.Path, "/")
		var slots []int
		for i, s := range parts {
			if s == "EXPR" {
				slots = append(slots, i)
			}
		}
		if len(slots) == 0 || len(slots) > 4 {
			continue
		}
		bound := make(map[int]string, len(slots))
		routeBound, requestBound, unresolved := false, false, false
		for _, slot := range slots {
			values := map[string]struct{}{}
			if (r.Method == "" || r.Method == "GET") && slot >= 2 && parts[slot-1] != "" && parts[slot-1] != "EXPR" {
				for _, page := range contexts {
					// CDN imports keep their resource origin, while document-owned
					// request targets may use that document's observed route values.
					ownedRequest := requestPath && sameOrigin(u, document) && sameOrigin(page, document)
					if !strings.EqualFold(page.Host, resource.Host) && !ownedRequest {
						continue
					}
					p := strings.Split(page.Path, "/")
					for i := 1; i+1 < len(p); i++ {
						if p[i] != parts[slot-1] {
							continue
						}
						if value := observedPathValue(p[i+1], dataPath); value != "" {
							values[value] = struct{}{}
							routeBound = true
						}
					}
				}
			}
			for _, peer := range reqs {
				if peer.Raw == r.Raw || !observedRequestPath(peer) {
					continue
				}
				peerURL, err := url.Parse(peer.Raw)
				if err != nil {
					continue
				}
				peerURL = resource.ResolveReference(peerURL)
				if !strings.EqualFold(peerURL.Scheme, u.Scheme) || !strings.EqualFold(peerURL.Host, u.Host) {
					continue
				}
				peerParts := strings.Split(peerURL.Path, "/")
				if slot >= len(peerParts) {
					continue
				}
				matches := true
				for i := 0; i < slot; i++ {
					if parts[i] != "EXPR" && parts[i] != peerParts[i] {
						matches = false
						break
					}
				}
				if !matches {
					continue
				}
				if value := observedPathValue(peerParts[slot], dataPath); value != "" {
					values[value] = struct{}{}
					requestBound = true
				}
			}
			if len(values) != 1 {
				unresolved = true
				break
			}
			for value := range values {
				bound[slot] = value
			}
		}
		if unresolved {
			continue
		}
		for slot, value := range bound {
			parts[slot] = value
		}
		u.Path = strings.Join(parts, "/")
		u.RawPath = ""
		candidate := r
		candidate.Raw = u.String()
		switch {
		case routeBound && requestBound:
			candidate.Source = "js:observed-context"
		case requestBound:
			candidate.Source = "js:request-context"
		default:
			candidate.Source = "js:route-context"
		}
		candidate.Confidence = ""
		if !c.reserveRouteContextExpand(candidate.Method + "\x00" + candidate.Raw) {
			continue
		}
		added = append(added, candidate)
	}
	return append(reqs, added...)
}

func observedPathValue(value string, dataPath bool) string {
	if value == "" || value == "." || value == ".." || strings.ContainsAny(value, "/\\?#{}:") {
		return ""
	}
	if dataPath && strings.Contains(value, ".") {
		return ""
	}
	return value
}

func observedRequestPath(request base.Request) bool {
	if request.Confidence == "clue" || request.Confidence == "template" {
		return false
	}
	return request.Evidence == "request-call" || request.Evidence == "executed-request-call" ||
		strings.HasSuffix(request.Source, ":request")
}

func (c *Crawler) reserveRouteContextExpand(key string) bool {
	if c.opts.MaxRouteExpand <= 0 {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.routeContextExpanded == nil {
		c.routeContextExpanded = make(map[string]struct{})
	}
	if _, exists := c.routeContextExpanded[key]; exists {
		return false
	}
	if c.routeExpanded >= c.opts.MaxRouteExpand {
		c.noteCompletion("route_expand_limit", 1)
		return false
	}
	c.routeContextExpanded[key] = struct{}{}
	c.routeExpanded++
	return true
}
