package crawler

import "context"

// Resource dependencies are part of their containing page's initialization,
// rather than another complete navigation layer. Dispatch bounded waves so a
// newly observed dependency does not wait behind hundreds of sibling pages.
// Page children still wait for the next BFS layer. Existing dispatch dedupe,
// depth limits and fetch budgets remain authoritative.
func (c *Crawler) runResourceLevel(ctx context.Context, pending []task) []task {
	var next []task
	wave := 5 * c.opts.Concurrency
	if wave > 40 {
		wave = 40
	}
	if wave < 5 {
		wave = 5
	}
	for len(pending) > 0 && ctx.Err() == nil {
		c.mu.Lock()
		exhausted := c.opts.MaxURLs > 0 && c.fetched >= c.opts.MaxURLs
		c.mu.Unlock()
		if exhausted {
			c.noteCompletion("url_limit", 1)
			break
		}
		n := wave
		if n > len(pending) {
			n = len(pending)
		}
		found := c.runLevel(ctx, pending[:n])
		pending = pending[n:]
		var dependencies []task
		for _, t := range found {
			if resourceTask(t) {
				dependencies = append(dependencies, t)
			} else {
				next = append(next, t)
			}
		}
		if len(dependencies) > 0 {
			pending = append(dependencies, pending...)
			pending = c.dedupeAndMark(pending)
			if c.opts.StableHostQuota {
				pending = orderTasksStable(pending)
			} else {
				pending = orderTasks(pending)
			}
		}
	}
	return next
}
