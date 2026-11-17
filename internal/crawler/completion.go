package crawler

import (
	"context"
	"errors"
	"sort"

	"github.com/winezer0/basecrawler/base"
)

// Completion describes bounded traversal, not proof that every site URL exists in output.
type Completion struct {
	Status            string             `json:"status"`
	Complete          bool               `json:"complete"`
	RequestsAttempted int                `json:"requests_attempted"`
	Reasons           []CompletionReason `json:"reasons"`
	Limits            []base.LimitEvent  `json:"extraction_limits,omitempty"`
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
	} else if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		c.noteCompletion("canceled", 1)
	} else if err != nil {
		c.noteCompletion("fatal_error", 1)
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
	r := Completion{Status: "complete", Complete: true, RequestsAttempted: c.requestsAttempted, Reasons: []CompletionReason{}, Limits: c.limits.Events()}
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
	return r
}
