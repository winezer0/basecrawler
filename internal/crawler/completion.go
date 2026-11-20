package crawler

import (
	"context"
	"errors"
	"net/url"
	"sort"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/fetcher"
)

// Completion describes bounded traversal, not proof that every site URL exists in output.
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
	Sequence         int    `json:"sequence"`
	RequestedURL     string `json:"requested_url"`
	FinalURL         string `json:"final_url,omitempty"`
	Method           string `json:"method"`
	Referer          string `json:"referer,omitempty"`
	Source           string `json:"source,omitempty"`
	Evidence         string `json:"evidence,omitempty"`
	Depth            int    `json:"depth"`
	RelativeEndpoint bool   `json:"relative_endpoint,omitempty"`
	StatusCode       int    `json:"http_status,omitempty"`
	State            string `json:"state"`
	Error            string `json:"error,omitempty"`
}

type PendingRequest struct {
	URL              string `json:"url"`
	Referer          string `json:"referer,omitempty"`
	Source           string `json:"source,omitempty"`
	Evidence         string `json:"evidence,omitempty"`
	Depth            int    `json:"depth"`
	RelativeEndpoint bool   `json:"relative_endpoint,omitempty"`
	Reason           string `json:"reason"`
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
		if c.attemptedURLs[t.url.String()] {
			continue
		}
		key := t.url.String()
		pending := PendingRequest{
			URL: key, Referer: t.referer, Source: t.source,
			Evidence: t.evidence, Depth: t.depth, RelativeEndpoint: t.relativeEndpoint,
		}
		if previous, ok := c.pendingRequests[key]; ok {
			pending.Reason = previous.Reason
		}
		c.pendingRequests[key] = pending
	}
}

func (c *Crawler) beginRequest(t task) {
	if t.url == nil {
		return
	}
	key := t.url.String()
	c.completionMu.Lock()
	defer c.completionMu.Unlock()
	c.requestsAttempted++
	if c.attemptedURLs == nil {
		c.attemptedURLs = map[string]bool{}
	}
	c.attemptedURLs[key] = true
	delete(c.pendingRequests, key)
	if c.requestAttempts == nil {
		c.requestAttempts = map[string]RequestAttempt{}
	}
	method := strings.ToUpper(strings.TrimSpace(t.method))
	if method == "" {
		method = "GET"
	}
	c.requestAttempts[key] = RequestAttempt{
		Sequence:         c.requestsAttempted,
		RequestedURL:     key,
		Method:           method,
		Referer:          t.referer,
		Source:           t.source,
		Evidence:         t.evidence,
		Depth:            t.depth,
		RelativeEndpoint: t.relativeEndpoint,
		State:            "in_flight",
	}
}

func (c *Crawler) finishRequest(t task, res *fetcher.Response, err error) {
	if t.url == nil {
		return
	}
	key := t.url.String()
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
	}
	c.requestAttempts[key] = attempt
}

func (c *Crawler) markPendingReason(u *url.URL, reason string) {
	if u == nil || reason == "" {
		return
	}
	c.completionMu.Lock()
	defer c.completionMu.Unlock()
	if pending, ok := c.pendingRequests[u.String()]; ok {
		pending.Reason = reason
		c.pendingRequests[u.String()] = pending
	}
}

func (c *Crawler) markAllPending(reason string) {
	if reason == "" {
		return
	}
	c.completionMu.Lock()
	defer c.completionMu.Unlock()
	for key, pending := range c.pendingRequests {
		if pending.Reason == "" || pending.Reason == "not_dispatched" {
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
		r.Requests = append(r.Requests, attempt)
	}
	sort.Slice(r.Requests, func(i, j int) bool { return r.Requests[i].RequestedURL < r.Requests[j].RequestedURL })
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
		r.Complete = false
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
	reason := "not_dispatched"
	for _, code := range []string{"url_limit", "host_page_limit", "timeout", "canceled"} {
		if counts[code] > 0 {
			reason = code
		}
	}
	for _, pending := range c.pendingRequests {
		if pending.Reason == "" {
			pending.Reason = reason
		}
		r.Unvisited = append(r.Unvisited, pending)
	}
	sort.Slice(r.Unvisited, func(i, j int) bool { return r.Unvisited[i].URL < r.Unvisited[j].URL })
	return r
}
