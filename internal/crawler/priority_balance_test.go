package crawler

import (
	"fmt"
	"net/url"
	"testing"
)

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse URL %q: %v", raw, err)
	}
	return u
}

func TestChunkQueueDoesNotStarvePages(t *testing.T) {
	var in []task
	for i := 0; i < 100; i++ {
		in = append(in, priorityTask(fmt.Sprintf("/_app/%03d.js", i), "script", false))
	}
	in = append(in, priorityTask("/playground", "a", false))
	for _, stable := range []bool{false, true} {
		var got []task
		if stable {
			got = orderTasksStable(in)
		} else {
			got = orderTasks(in)
		}
		if got[0].url.Path != "/_app/000.js" || got[4].url.Path != "/playground" {
			t.Fatalf("page starved: stable=%v first=%v", stable, taskOrder(got[:6]))
		}
	}
	if !shouldDeferPage("next-data:route", "", false) {
		t.Fatal("derived data must not starve observed navigation")
	}
	if !shouldDeferPage("inline-script:relative", "", false) {
		t.Fatal("relative inline-script clues must not starve observed navigation")
	}
	if !shouldDeferPage("inline-json:nuxt-data:relative", "", false) {
		t.Fatal("relative hydration clues must not starve observed navigation")
	}
}

func TestRelativeEndpointPriorityAfterAnchors(t *testing.T) {
	anchor := priorityTask("/docs/observed", "a", false)
	anchor.url = mustURL(t, "https://docs.example/docs/observed")
	relative := priorityTask("/docs/generated/", "inline-script:relative", true)
	relative.url = mustURL(t, "https://docs.example/docs/generated/")
	relative.evidence = "relative-endpoint"
	relative.relativeEndpoint = shouldPromoteRelativeEndpoint(relative.source, relative.evidence, relative.url, mustURL(t, "https://docs.example/docs/index"))
	relative.deferPage = shouldDeferPage(relative.source, "", false) && !relative.relativeEndpoint
	ordinary := priorityTask("/docs/other", "link", false)
	ordinary.url = mustURL(t, "https://docs.example/docs/other")

	c := &Crawler{opts: DefaultOptions()}
	got := c.fairFrontier([]task{ordinary, relative, anchor})
	if len(got) != 3 || got[0].source != "a" || !got[1].relativeEndpoint || got[2].source != "link" {
		t.Fatalf("relative endpoints should follow observed anchors and precede ordinary pages: %v", taskOrder(got))
	}
}

func TestRelativeEndpointReceivesBoundedSlotsInLargeAnchorFrontier(t *testing.T) {
	pending := make([]task, 0, 34)
	for i := 0; i < 32; i++ {
		anchor := priorityTask(fmt.Sprintf("/docs/observed-%02d", i), "a", false)
		anchor.depth = 1
		pending = append(pending, anchor)
	}
	for i := 0; i < 2; i++ {
		relative := priorityTask(fmt.Sprintf("/docs/generated-%02d/", i), "inline-script:relative", true)
		relative.depth = 1
		relative.deferPage = false
		relative.relativeEndpoint = true
		pending = append(pending, relative)
	}

	c := &Crawler{opts: DefaultOptions()}
	ordered := c.fairFrontier(pending)
	var relativePositions []int
	for i, item := range ordered {
		if item.relativeEndpoint {
			relativePositions = append(relativePositions, i)
		}
	}
	if len(relativePositions) != 2 || relativePositions[0] >= relativeEndpointPageInterval || relativePositions[1] >= 2*relativeEndpointPageInterval {
		t.Fatalf("contextual routes did not receive bounded slots: positions=%v order=%v", relativePositions, taskOrder(ordered))
	}
	if ordered[0].source != "a" {
		t.Fatalf("observed anchor should retain the first slot: %+v", ordered[0])
	}
}

func TestRelativeEndpointPromotionRequiresPathContext(t *testing.T) {
	reference := mustURL(t, "https://docs.example/en/vue/components")
	for _, source := range []string{"inline-script:relative", "inline-json:nuxt-data:relative"} {
		if !shouldPromoteRelativeEndpoint(source, "relative-endpoint", mustURL(t, "https://docs.example/en/vue/pages/"), reference) {
			t.Fatalf("expected contextual endpoint to promote for %s", source)
		}
	}
	for _, candidate := range []string{"https://docs.example/pages/", "https://docs.example/en/pages/", "https://elsewhere.example/en/vue/pages/"} {
		if shouldPromoteRelativeEndpoint("inline-script:relative", "relative-endpoint", mustURL(t, candidate), reference) {
			t.Fatalf("endpoint outside page context promoted: %s", candidate)
		}
	}
	if shouldPromoteRelativeEndpoint("inline-script:relative", "literal", mustURL(t, "https://docs.example/en/vue/pages/"), reference) {
		t.Fatal("ordinary literal must not promote")
	}
}

func TestSelfExpandingRelativeEndpointRequiresRepeatedContext(t *testing.T) {
	tests := []struct {
		name      string
		source    string
		evidence  string
		candidate string
		reference string
		want      bool
	}{
		{
			name:      "candidate repeats a long context",
			source:    "inline-script:relative",
			evidence:  "relative-endpoint",
			candidate: "https://docs.example/en/concepts/components/en-/en/concepts/components/pages/",
			reference: "https://docs.example/en/concepts/components/",
			want:      true,
		},
		{
			name:      "child of already repeated context",
			source:    "inline-json:nuxt-data:relative",
			evidence:  "relative-endpoint",
			candidate: "https://docs.example/en/concepts/components/en-/en/concepts/components/pages/",
			reference: "https://docs.example/en/concepts/components/en-/en/concepts/components/",
			want:      true,
		},
		{
			name:      "candidate repeats one directory segment three times",
			source:    "inline-script:relative",
			evidence:  "relative-endpoint",
			candidate: "https://docs.example/en/concepts/components/pages/pages/pages/",
			reference: "https://docs.example/en/concepts/components/pages/pages/",
			want:      true,
		},
		{
			name:      "candidate repeats a three-segment context without a gap",
			source:    "inline-script:relative",
			evidence:  "relative-endpoint",
			candidate: "https://docs.example/en/concepts/components/pages/pages/utils/pages/pages/utils/",
			reference: "https://docs.example/en/concepts/components/pages/pages/utils/",
			want:      true,
		},
		{
			name:      "two same-name segments are not enough",
			source:    "inline-script:relative",
			evidence:  "relative-endpoint",
			candidate: "https://docs.example/docs/api/api/",
			reference: "https://docs.example/docs/api/",
		},
		{
			name:      "candidate repeats a two-segment context without overlap",
			source:    "inline-script:relative",
			evidence:  "relative-endpoint",
			candidate: "https://docs.example/en/concepts/components/pages/utils/pages/utils/",
			reference: "https://docs.example/en/concepts/components/pages/utils/",
			want:      true,
		},
		{
			name:      "observed link is outside heuristic",
			source:    "link",
			evidence:  "relative-endpoint",
			candidate: "https://docs.example/en/concepts/components/en-/en/concepts/components/pages/",
			reference: "https://docs.example/en/concepts/components/",
		},
		{
			name:      "unrelated path is outside heuristic",
			source:    "inline-script:relative",
			evidence:  "relative-endpoint",
			candidate: "https://docs.example/en/concepts/components/pages/",
			reference: "https://docs.example/en/concepts/components/",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isSelfExpandingRelativeEndpoint(tt.source, tt.evidence, mustURL(t, tt.candidate), mustURL(t, tt.reference))
			if got != tt.want {
				t.Fatalf("isSelfExpandingRelativeEndpoint() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSelfURLSlashAliasRequiresMetadataAndSlashOnlyDifference(t *testing.T) {
	reference := mustURL(t, "https://docs.example/en/concepts/components/pages/pages/utils/")
	if !isSelfURLSlashAlias("link", "link", "href", mustURL(t, "https://docs.example/en/concepts/components/pages/pages/utils"), reference) {
		t.Fatal("same document path without a trailing slash should be a self URL alias")
	}
	if !isSelfURLSlashAlias("meta-og:url", "meta", "content", mustURL(t, "https://docs.example/en/concepts/components/pages/pages/utils"), reference) {
		t.Fatal("same OpenGraph URL with a trailing-slash difference should be a self URL alias")
	}
	for _, test := range []struct {
		name      string
		source    string
		tag       string
		attribute string
		candidate string
	}{
		{name: "anchor", source: "link", tag: "a", attribute: "href", candidate: "https://docs.example/en/concepts/components/pages/pages/utils"},
		{name: "wrong metadata source", source: "meta-description", tag: "meta", attribute: "content", candidate: "https://docs.example/en/concepts/components/pages/pages/utils"},
		{name: "different path", source: "link", tag: "link", attribute: "href", candidate: "https://docs.example/en/concepts/components/pages/pages/other"},
		{name: "different query", source: "meta-og:url", tag: "meta", attribute: "content", candidate: "https://docs.example/en/concepts/components/pages/pages/utils?view=all"},
		{name: "different origin", source: "link", tag: "link", attribute: "href", candidate: "https://cdn.example/en/concepts/components/pages/pages/utils"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if isSelfURLSlashAlias(test.source, test.tag, test.attribute, mustURL(t, test.candidate), reference) {
				t.Fatalf("unexpected canonical alias: %s", test.candidate)
			}
		})
	}
}

func TestLargeNavigationFrontierGetsMorePageSlots(t *testing.T) {
	var in []task
	for i := 0; i < 40; i++ {
		in = append(in, priorityTask(fmt.Sprintf("/_app/%03d.js", i), "script", false))
	}
	for i := 0; i < 30; i++ {
		in = append(in, priorityTask(fmt.Sprintf("/docs/%03d", i), "a", false))
	}

	for _, order := range []func([]task) []task{orderTasks, orderTasksStable} {
		got := order(in)
		if got[2].source != "a" {
			t.Fatalf("large page backlog did not get a slot after two assets: %v", taskOrder(got[:5]))
		}
	}
}

func TestNavigationBranchesShareBudget(t *testing.T) {
	var in []task
	for i := 0; i < 40; i++ {
		in = append(in, priorityTask(fmt.Sprintf("/_app/%03d.js", i), "script", false))
	}
	for i := 0; i < 100; i++ {
		in = append(in, priorityTask(fmt.Sprintf("/docs/%03d", i), "a", false))
	}
	in = append(in, priorityTask("/playground", "a", false))
	got := orderTasksStable(in)
	position := len(got)
	for i := 0; i < 10 && i < len(got); i++ {
		if got[i].url.Path == "/playground" {
			position = i
			break
		}
	}
	if position >= 10 {
		t.Fatalf("dense branch starved navigation: %v", taskOrder(got[:10]))
	}
}

func TestCompiledContextPrecedesNavigationHubs(t *testing.T) {
	hub := priorityTask("/v1", "js", false)
	hub.boost = true
	context := priorityTask("/index.js", "sourcemap:generated", false)
	context.boost = true
	for _, order := range []func([]task) []task{orderTasks, orderTasksStable} {
		got := order([]task{hub, context})
		if got[0].source != "sourcemap:generated" {
			t.Fatalf("API context starved: %v", taskOrder(got))
		}
	}
}
