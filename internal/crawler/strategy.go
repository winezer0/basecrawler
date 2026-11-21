package crawler

import "context"

func (c *Crawler) crawlDepthFirst(ctx context.Context, seeds, bootstrap []task) {
	queue := c.dedupeAndMark(append(seeds, bootstrap...))
	for len(queue) > 0 && ctx.Err() == nil {
		// Preserve navigation-hub and pagination priority across descendants;
		// otherwise one deep branch can starve an already observed site entry.
		for i, t := range queue {
			if t.boost {
				queue[0], queue[i] = queue[i], queue[0]
				break
			}
		}
		t := queue[0]
		queue = queue[1:]
		if c.opts.MaxDepth > 0 && t.depth > c.opts.MaxDepth {
			continue
		}
		c.mu.Lock()
		limited := c.opts.MaxURLs > 0 && c.fetched >= c.opts.MaxURLs
		c.mu.Unlock()
		if limited {
			c.noteCompletion("url_limit", 1)
			c.markAllPending("url_limit")
			return
		}
		next := c.runLevel(ctx, []task{t})
		if c.opts.StableHostQuota {
			next = orderTasksStable(next)
		} else {
			next = orderTasks(next)
		}
		queue = c.dedupeAndMark(append(next, queue...))
	}
}
