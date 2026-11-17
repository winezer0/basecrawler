package parse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/winezer0/basecrawler/base"
)

func TestNextFlightTruncationStats(t *testing.T) {
	var b strings.Builder
	b.WriteString(`self.__next_f.push([1,"`)
	for i := 0; i < maxFlightPaths+10; i++ {
		fmt.Fprintf(&b, `\"\/page\/%d\",`, i)
	}
	b.WriteString(`"])`)

	r := &base.LimitReport{}
	reqs := FromNextFlightWithLimits(b.String(), r)
	if len(reqs) != maxFlightPaths {
		t.Fatalf("产出 %d 条，期望 %d", len(reqs), maxFlightPaths)
	}
	assertOnlyEvent_nextjs(t, r, base.LimitNextFlight, maxFlightPaths+10, maxFlightPaths)
}

func TestNextFlightTruncationPrioritizesRoutes(t *testing.T) {
	const chunkCount = maxFlightPaths + 10
	const routeCount = 2
	var b strings.Builder
	b.WriteString(`self.__next_f.push([1,"`)
	for i := 0; i < chunkCount; i++ {
		fmt.Fprintf(&b, `\"/_next/static/chunks/%d.js\",`, i)
	}
	for i := 0; i < routeCount; i++ {
		fmt.Fprintf(&b, `\"/docs/route-%d\",`, i)
	}
	b.WriteString(`"])`)

	r := &base.LimitReport{}
	got := FromNextFlightWithLimits(b.String(), r)
	if len(got) != maxFlightPaths {
		t.Fatalf("got %d requests, want %d", len(got), maxFlightPaths)
	}
	for i := 0; i < routeCount; i++ {
		want := fmt.Sprintf("/docs/route-%d", i)
		if got[i].Raw != want || got[i].Kind != "" {
			t.Fatalf("request %d = %+v, want prioritized route %q", i, got[i], want)
		}
	}
	assertOnlyEvent_nextjs(t, r, base.LimitNextFlight, chunkCount+routeCount, maxFlightPaths)
}

func assertOnlyEvent_nextjs(t *testing.T, r *base.LimitReport, kind base.LimitKind, candidates, emitted int) {
	t.Helper()
	events := r.Events()
	if len(events) != 1 {
		t.Fatalf("Events = %+v，期望恰好 1 个", events)
	}
	e := events[0]
	if e.Kind != kind || e.Candidates != candidates || e.Emitted != emitted ||
		e.Truncated != candidates-emitted {
		t.Fatalf("Event = %+v，期望 kind=%s candidates=%d emitted=%d", e, kind, candidates, emitted)
	}
}
