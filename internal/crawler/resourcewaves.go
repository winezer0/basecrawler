package crawler

import "context"

// Resource dependencies are part of their containing page's initialization,
// rather than another complete navigation layer. Dispatch bounded waves so a
// newly observed dependency does not wait behind hundreds of sibling pages.
// Navigation has an independent reserved lane with a bounded lookahead slot.
// Existing dispatch dedupe, depth limits and fetch budgets remain authoritative.
func (c *Crawler) runResourceLevel(ctx context.Context, pending []task) []task {
	c.trackPending(pending)
	wave := 5 * c.opts.Concurrency
	if wave > 40 {
		wave = 40
	}
	if wave < 5 {
		wave = 5
	}
	frontierWave := 0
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
		// Rebalance on every wave, including newly discovered pages. Resource
		// chains must not hold the entire next navigation layer hostage.
		pending = c.fairFrontierWithHydrationSlot(pending, frontierWave%2 == 1)
		frontierWave++
		c.rememberSchedule(pending[:n])
		found := c.runLevel(ctx, pending[:n])
		pending = pending[n:]
		if len(found) > 0 {
			pending = append(pending, found...)
			pending = c.dedupeAndMark(pending)
		}
	}
	return nil
}
