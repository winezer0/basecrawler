package crawler

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"sort"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/fetcher"
)

// Completion describes bounded traversal, not proof that every site URL exists in output.
// Complete tracks whether actionable traversal work was exhausted; response-status
// warnings remain visible in Status and Reasons without implying queued work remains.
type Completion struct {
	Status            string             `json:"status"`
	Complete          bool               `json:"complete"`
	RequestsAttempted int                `json:"requests_attempted"`
	WireRequests      int64              `json:"wire_requests_attempted"`
	RetryAttempts     int64              `json:"retry_attempts"`
	Requests          []RequestAttempt   `json:"requests,omitempty"`
	Reasons           []CompletionReason `json:"reasons"`
	Limits            []base.LimitEvent  `json:"extraction_limits,omitempty"`
	Unvisited         []PendingRequest   `json:"unvisited,omitempty"`
}

// RequestAttempt records the requested URL separately from the final URL
// reached after redirects, including requests interrupted by the crawl limit.
type RequestAttempt struct {
	ResponseAssessment *ResponseAssessment `json:"response_assessment,omitempty"`
	bodyFingerprint    [32]byte
	Sequence           int               `json:"sequence"`
	RequestedURL       string            `json:"requested_url"`
	FinalURL           string            `json:"final_url,omitempty"`
	Method             string            `json:"method"`
	Referer            string            `json:"referer,omitempty"`
	Source             string            `json:"source,omitempty"`
	Evidence           string            `json:"evidence,omitempty"`
	Depth              int               `json:"depth"`
	RelativeEndpoint   bool              `json:"relative_endpoint,omitempty"`
	StatusCode         int               `json:"http_status,omitempty"`
	ContentType        string            `json:"content_type,omitempty"`
	Truncated          bool              `json:"truncated,omitempty"`
	ProtocolHeaders    map[string]string `json:"protocol_headers,omitempty"`
	// AuthoredHeaders are explicit per-request inputs, not a wire-header capture.
	AuthoredHeaders map[string]string `json:"authored_headers"`
	DocumentURL     string            `json:"document_url,omitempty"`
	State           string            `json:"state"`
	Error           string            `json:"error,omitempty"`
}

type PendingRequest struct {
	URL              string `json:"url"`
	Method           string `json:"method"`
	QueueState       string `json:"queue_state"`
	Referer          string `json:"referer,omitempty"`
	Source           string `json:"source,omitempty"`
	Evidence         string `json:"evidence,omitempty"`
	Depth            int    `json:"depth"`
	RelativeEndpoint bool   `json:"relative_endpoint,omitempty"`
	Reason           string `json:"reason"`
	DocumentURL      string `json:"document_url,omitempty"`
}

func requestMethod(method string) string {
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		return "GET"
	}
	return method
}

func requestIdentity(method, rawURL string) string {
	return requestMethod(method) + "\x00" + rawURL
}

func attemptIdentity(t task) string {
	key := requestIdentity(t.method, t.url.String())
	if len(t.headers) != 0 {
		headers, _ := json.Marshal(t.headers)
		key += "\x00" + string(headers)
	}
	if t.responseInput {
		key += "\x00" + responsePartition(t)
	}
	return key
}

func pendingTaskIdentity(t task) string {
	if t.responseInput {
		return dispatchTaskKey(t)
	}
	return requestIdentity(t.method, t.url.String())
}

func protocolRequestHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	allowed := map[string]struct{}{
		"rsc": {}, "next-router-prefetch": {}, "next-router-segment-prefetch": {},
		"next-router-state-tree": {}, "next-url": {}, "x-deployment-id": {},
	}
	result := make(map[string]string)
	for name, value := range headers {
		name = strings.ToLower(strings.TrimSpace(name))
		if _, ok := allowed[name]; ok {
			result[name] = value
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func (c *Crawler) trackPending(tasks []task) {
	c.completionMu.Lock()
	defer c.completionMu.Unlock()
	if c.pendingRequests == nil {
		c.pendingRequests = map[string]PendingRequest{}
	}
	for _, t := range tasks {
		if t.url == nil {
			continue
		}
		method := requestMethod(t.method)
		key := pendingTaskIdentity(t)
		if c.attemptedURLs[key] {
			continue
		}
		pending := PendingRequest{
			URL: t.url.String(), Method: method, QueueState: "queued", Referer: t.referer, Source: t.source,
			Evidence: t.evidence, Depth: t.depth, RelativeEndpoint: t.relativeEndpoint,
		}
		if t.documentURL != nil {
			pending.DocumentURL = t.documentURL.String()
		}
		if previous, ok := c.pendingRequests[key]; ok && previous.QueueState != "not_queued" {
			pending.Reason = previous.Reason
		}
		c.pendingRequests[key] = pending
	}
}

func (c *Crawler) recordDeferredRequest(t task, reason string) {
	if t.url == nil || reason == "" {
		return
	}
	method := requestMethod(t.method)
	key := requestIdentity(method, t.url.String())
	c.completionMu.Lock()
	defer c.completionMu.Unlock()
	if c.pendingRequests == nil {
		c.pendingRequests = map[string]PendingRequest{}
	}
	if c.attemptedURLs[key] {
		return
	}
	if existing, ok := c.pendingRequests[key]; ok && existing.QueueState != "not_queued" {
		return
	}
	c.pendingRequests[key] = PendingRequest{
		URL: t.url.String(), Method: method, QueueState: "not_queued",
		Referer: t.referer, Source: t.source, Evidence: t.evidence,
		Depth: t.depth, RelativeEndpoint: t.relativeEndpoint, Reason: reason,
	}
}

func (c *Crawler) recordDeferred(r base.Request, baseURL *url.URL, depth int, referer, reason string) {
	u, ok := c.frontier.Resolve(r.Raw, baseURL)
	if !ok {
		return
	}
	c.recordDeferredRequest(task{
		url: u, method: r.Method, source: r.Source, evidence: r.Evidence,
		depth: depth, referer: referer,
		relativeEndpoint: shouldPromoteRelativeEndpoint(r.Source, r.Evidence, u, baseURL),
	}, reason)
}

func (c *Crawler) beginRequest(t task) {
	if t.url == nil {
		return
	}
	key := pendingTaskIdentity(t)
	c.completionMu.Lock()
	defer c.completionMu.Unlock()
	c.requestsAttempted++
	if c.attemptedURLs == nil {
		c.attemptedURLs = map[string]bool{}
	}
	c.attemptedURLs[key] = true
	c.attemptedURLs[requestIdentity(t.method, t.url.String())] = true
	delete(c.pendingRequests, key)
	input := t
	input.responseInput = true
	inputKey := pendingTaskIdentity(input)
	c.attemptedURLs[inputKey] = true
	delete(c.pendingRequests, inputKey)
	if c.requestAttempts == nil {
		c.requestAttempts = map[string]RequestAttempt{}
	}
	method := requestMethod(t.method)
	c.requestAttempts[attemptIdentity(t)] = RequestAttempt{
		Sequence:         c.requestsAttempted,
		RequestedURL:     t.url.String(),
		Method:           method,
		Referer:          t.referer,
		Source:           t.source,
		Evidence:         t.evidence,
		Depth:            t.depth,
		RelativeEndpoint: t.relativeEndpoint,
		ProtocolHeaders:  protocolRequestHeaders(t.headers),
		AuthoredHeaders:  maps.Clone(t.headers),
		State:            "in_flight",
	}
	if t.documentURL != nil {
		attempt := c.requestAttempts[attemptIdentity(t)]
		attempt.DocumentURL = t.documentURL.String()
		c.requestAttempts[attemptIdentity(t)] = attempt
	}
}

func (c *Crawler) finishRequest(t task, res *fetcher.Response, err error) {
	if t.url == nil {
		return
	}
	key := attemptIdentity(t)
	c.completionMu.Lock()
	defer c.completionMu.Unlock()
	attempt, ok := c.requestAttempts[key]
	if !ok {
		return
	}
	attempt.State = "complete"
	if err != nil {
		attempt.Error = err.Error()
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			attempt.State = "timeout"
		case errors.Is(err, context.Canceled):
			attempt.State = "canceled"
		default:
			attempt.State = "failed"
		}
	}
	if res != nil {
		if res.URL != nil {
			attempt.FinalURL = res.URL.String()
		}
		attempt.StatusCode = res.StatusCode
		attempt.ContentType = res.ContentType
		attempt.Truncated = res.Truncated
		attempt.bodyFingerprint = responseFingerprint(res)
	}
	c.requestAttempts[key] = attempt
}

func (c *Crawler) markPendingReason(method string, u *url.URL, reason string) {
	if u == nil || reason == "" {
		return
	}
	c.completionMu.Lock()
	defer c.completionMu.Unlock()
	key := requestIdentity(method, u.String())
	if pending, ok := c.pendingRequests[key]; ok && pending.QueueState != "not_queued" {
		pending.Reason = reason
		c.pendingRequests[key] = pending
	}
}

func (c *Crawler) markAllPending(reason string) {
	if reason == "" {
		return
	}
	c.completionMu.Lock()
	defer c.completionMu.Unlock()
	for key, pending := range c.pendingRequests {
		if pending.QueueState != "not_queued" && (pending.Reason == "" || pending.Reason == "not_dispatched") {
			pending.Reason = reason
			c.pendingRequests[key] = pending
		}
	}
}

func contextStopReason(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return ""
	}
}

type CompletionReason struct {
	Code  string `json:"code"`
	Count int    `json:"count"`
}

func (c *Crawler) noteCompletion(code string, count int) {
	if count <= 0 {
		return
	}
	c.completionMu.Lock()
	defer c.completionMu.Unlock()
	if c.completionReasons == nil {
		c.completionReasons = map[string]int{}
	}
	c.completionReasons[code] += count
}

func completionReasonBlocksComplete(code string) bool {
	switch code {
	case "http_status_error", "request_filtered_css_suffix":
		return false
	default:
		return true
	}
}

func (c *Crawler) finishCompletion(ctx context.Context, err error) {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		c.noteCompletion("timeout", 1)
		c.markAllPending("timeout")
	} else if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		c.noteCompletion("canceled", 1)
		c.markAllPending("canceled")
	} else if err != nil {
		c.noteCompletion("fatal_error", 1)
		c.markAllPending("fatal_error")
	}
	if n := c.frontier.Dropped(); n > 0 {
		c.noteCompletion("seen_limit", n)
	}
	c.completionMu.Lock()
	c.completionFinished = true
	c.completionMu.Unlock()
}

func (c *Crawler) Completion() Completion {
	c.completionMu.Lock()
	defer c.completionMu.Unlock()
	var metrics fetcher.Metrics
	if c.fetcher != nil {
		metrics = c.fetcher.Metrics()
	}
	r := Completion{
		Status: "complete", Complete: true,
		RequestsAttempted: c.requestsAttempted,
		WireRequests:      metrics.WireRequests, RetryAttempts: metrics.RetryAttempts,
		Requests: []RequestAttempt{}, Reasons: []CompletionReason{}, Limits: c.limits.Events(),
	}
	for _, attempt := range c.requestAttempts {
		attempt.ProtocolHeaders = maps.Clone(attempt.ProtocolHeaders)
		attempt.AuthoredHeaders = maps.Clone(attempt.AuthoredHeaders)
		r.Requests = append(r.Requests, attempt)
	}
	sort.Slice(r.Requests, func(i, j int) bool {
		if r.Requests[i].RequestedURL == r.Requests[j].RequestedURL {
			if r.Requests[i].Method == r.Requests[j].Method {
				return r.Requests[i].Sequence < r.Requests[j].Sequence
			}
			return r.Requests[i].Method < r.Requests[j].Method
		}
		return r.Requests[i].RequestedURL < r.Requests[j].RequestedURL
	})
	assessResponses(r.Requests)
	counts := map[string]int{}
	for code, count := range c.completionReasons {
		counts[code] = count
	}
	for _, event := range r.Limits {
		counts["extraction_limit:"+string(event.Kind)] += event.Truncated
	}
	for code, count := range counts {
		r.Reasons = append(r.Reasons, CompletionReason{Code: code, Count: count})
	}
	sort.Slice(r.Reasons, func(i, j int) bool { return r.Reasons[i].Code < r.Reasons[j].Code })
	if len(r.Reasons) > 0 {
		r.Status = "limited"
	}
	for code, count := range counts {
		if count > 0 && completionReasonBlocksComplete(code) {
			r.Complete = false
			break
		}
	}
	for _, code := range []string{"request_failure", "analysis_failure"} {
		if counts[code] > 0 {
			r.Status = "partial_failure"
		}
	}
	for _, pair := range [][2]string{{"fatal_error", "failed"}, {"canceled", "canceled"}, {"timeout", "timed_out"}} {
		if counts[pair[0]] > 0 {
			r.Status = pair[1]
		}
	}
	if !c.completionFinished {
		r.Status = "not_finished"
		r.Complete = false
	}
	for _, pending := range c.pendingRequests {
		if pending.Reason == "" && pending.QueueState != "not_queued" {
			pending.Reason = "not_dispatched"
		}
		r.Unvisited = append(r.Unvisited, pending)
	}
	sort.Slice(r.Unvisited, func(i, j int) bool { return r.Unvisited[i].URL < r.Unvisited[j].URL })
	queuedUnvisited := false
	for _, pending := range r.Unvisited {
		if pending.QueueState != "not_queued" {
			queuedUnvisited = true
			break
		}
	}
	if queuedUnvisited {
		r.Complete = false
		if r.Status == "complete" {
			r.Status = "limited"
		}
	}
	return r
}
