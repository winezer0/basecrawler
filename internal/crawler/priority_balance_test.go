package crawler

import (
	"fmt"
	"net/url"
	"testing"
)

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
	if !shouldDeferPage("inline-script:relative", "", true) {
		t.Fatal("unscoped inline-script relative clues must remain deferred")
	}
	if !shouldDeferPage("inline-json:nuxt-data:relative", "", true) {
		t.Fatal("unscoped hydration relative clues must remain deferred")
	}
}

func TestRelativeEndpointPromotionRequiresPathContext(t *testing.T) {
	reference := &url.URL{Scheme: "https", Host: "docs.example", Path: "/en/vue/components"}
	contextual := &url.URL{Scheme: "https", Host: "docs.example", Path: "/en/vue/pages/"}
	rootLevel := &url.URL{Scheme: "https", Host: "docs.example", Path: "/pages/"}
	sibling := &url.URL{Scheme: "https", Host: "docs.example", Path: "/en/pages/"}
	for _, source := range []string{"inline-script:relative", "inline-json:nuxt-data:relative"} {
		if !shouldPromoteRelativeEndpoint(source, "relative-endpoint", contextual, reference) {
			t.Fatalf("a contextual endpoint from %s should be promoted", source)
		}
	}
	for _, candidate := range []*url.URL{rootLevel, sibling} {
		if shouldPromoteRelativeEndpoint("inline-script:relative", "relative-endpoint", candidate, reference) {
			t.Fatalf("candidate outside the referring page subtree was promoted: %s", candidate)
		}
	}
	if shouldPromoteRelativeEndpoint("sitemap:relative", "relative-endpoint", contextual, reference) ||
		shouldPromoteRelativeEndpoint("inline-script:relative", "literal", contextual, reference) {
		t.Fatal("promotion must require a bounded relative-endpoint source")
	}

	asset := priorityTask("/assets/main.js", "script", false)
	asset.attribute = "src"
	navigation := priorityTask("/en/vue/overview", "a", false)
	navigation.url = &url.URL{Scheme: "https", Host: "docs.example", Path: "/en/vue/overview"}
	relative := priorityTask(contextual.Path, "inline-script:relative", true)
	relative.url = contextual
	relative.boost = shouldPromoteRelativeEndpoint(relative.source, "relative-endpoint", contextual, reference)
	relative.deferPage = shouldDeferPage(relative.source, "", true) && !relative.boost
	jsonRelativeURL := &url.URL{Scheme: "https", Host: "docs.example", Path: "/en/vue/utils/"}
	jsonRelative := priorityTask(jsonRelativeURL.Path, "inline-json:nuxt-data:relative", true)
	jsonRelative.url = jsonRelativeURL
	jsonRelative.boost = shouldPromoteRelativeEndpoint(jsonRelative.source, "relative-endpoint", jsonRelativeURL, reference)
	jsonRelative.deferPage = shouldDeferPage(jsonRelative.source, "", true) && !jsonRelative.boost
	hydration := priorityTask("/docs/hydrated/", "inline-json:nuxt-data", true)

	ordered := orderTasksStable([]task{asset, navigation, relative, jsonRelative, hydration})
	position := func(source string) int {
		for i, current := range ordered {
			if current.source == source {
				return i
			}
		}
		return len(ordered)
	}
	if position("inline-script:relative") > position("a") ||
		position("inline-script:relative") > position("inline-json:nuxt-data") ||
		position("inline-json:nuxt-data:relative") > position("inline-json:nuxt-data") {
		t.Fatalf("contextual script endpoints should use the bounded priority lane before bulk hydration: %v", taskOrder(ordered))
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
