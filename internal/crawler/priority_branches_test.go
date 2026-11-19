package crawler

import (
	"fmt"
	"strings"
	"testing"
)

func TestNestedBranchesShareBudgetWithoutDroppingTasks(t *testing.T) {
	for _, prefix := range []string{"/docs/", "/different-root/"} {
		var tasks []task
		for i := 0; i < 60; i++ {
			tasks = append(tasks, priorityTask(fmt.Sprintf("%sdense/%03d", prefix, i), "a", false))
		}
		tasks = append(tasks, priorityTask(prefix+"rare/detail", "a", false))
		got := interleavePathBranches(tasks, 0)
		if len(got) != len(tasks) || got[1].url.Path != prefix+"rare/detail" {
			t.Fatalf("branch starved: %v", taskOrder(got[:3]))
		}
		seen := map[string]bool{}
		for _, r := range got {
			if seen[r.url.String()] {
				t.Fatal("duplicate")
			}
			seen[r.url.String()] = true
		}
	}
}

func TestPageOnlyFrontierRotatesBranches(t *testing.T) {
	var in []task
	for i := 0; i < 20; i++ {
		in = append(in, priorityTask(fmt.Sprintf("/dense/%d", i), "a", false))
	}
	in = append(in, priorityTask("/rare/page", "a", false))
	got := orderTasks(in)
	if got[1].url.Path != "/rare/page" {
		t.Fatalf("page branch starved: %v", taskOrder(got[:3]))
	}
}

func TestHTMLImportsShareResourceLane(t *testing.T) {
	page := priorityTask("/page", "a", false)
	dep := priorityTask("/components/element.html", "link", false)
	dep.kind = "resource"
	got := orderTasks([]task{page, dep})
	if got[0].url.Path != dep.url.Path {
		t.Fatalf("import not treated as resource: %v", taskOrder(got))
	}
}

func TestBroadNavigationFrontierPreventsHTMLImportStarvation(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	var pending []task
	for i := 0; i < 12; i++ {
		page := priorityTask(fmt.Sprintf("/examples/framework-%02d/", i), "a", false)
		dep := priorityTask(fmt.Sprintf("/components/element-%02d.html", i), "link", false)
		dep.kind = "resource"
		pending = append(pending, dep, page)
	}

	ordered := c.fairFrontier(pending)
	if len(ordered) < 5 {
		t.Fatalf("scheduler returned only %d tasks", len(ordered))
	}
	pageSlots, resourceSlots := 0, 0
	for _, current := range ordered[:5] {
		if current.source == "a" {
			pageSlots++
		}
		if resourceTask(current) {
			resourceSlots++
		}
	}
	if pageSlots < 3 || resourceSlots == 0 {
		t.Fatalf("broad observed pages were starved or dependencies stopped: first wave has %d pages and %d resources: %v", pageSlots, resourceSlots, taskOrder(ordered[:5]))
	}
}

func TestBroadNavigationFrontierPrioritizesHTMLImportsOverStylesheets(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	var pending []task
	for i := 0; i < 12; i++ {
		style := priorityTask(fmt.Sprintf("/styles/app-%02d.css", i), "link", false)
		style.kind = "resource"
		pending = append(pending, style)
	}
	for i := 0; i < 8; i++ {
		pending = append(pending, priorityTask(fmt.Sprintf("/examples/framework-%02d/", i), "a", false))
	}
	imported := priorityTask("/components/element.html", "link", false)
	imported.kind = "resource"
	pending = append(pending, imported)

	ordered := c.fairFrontier(pending)
	foundImport, foundStylesheet := false, false
	for _, current := range ordered[:5] {
		foundImport = foundImport || current.url.Path == imported.url.Path
		foundStylesheet = foundStylesheet || strings.HasSuffix(current.url.Path, ".css")
	}
	if !foundImport || foundStylesheet {
		t.Fatalf("first broad-frontier wave should keep HTML imports and pages ahead of stylesheets: %v", taskOrder(ordered[:5]))
	}
}

func TestHydrationRoutesGetBoundedFrontierSlots(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	var pending []task
	for i := 0; i < 12; i++ {
		asset := priorityTask(fmt.Sprintf("/assets/app-%02d.js", i), "script", false)
		asset.attribute = "src"
		pending = append(pending, asset)
	}
	for i := 0; i < 12; i++ {
		pending = append(pending, priorityTask(fmt.Sprintf("/docs/page-%02d/", i), "a", false))
	}
	for i := 0; i < 12; i++ {
		pending = append(pending, priorityTask(fmt.Sprintf("/docs/hydrated-%02d/", i), "inline-json:nuxt-data", true))
	}
	pending = append(pending, priorityTask("/docs/from-relative-script/", "inline-json:nuxt-data:relative", true))
	pending = append(pending, priorityTask("/docs/from-inline-script/", "inline-script:relative", true))
	pending = append(pending, priorityTask("/noise/route", "js-ast:treesitter", true))

	ordered := c.fairFrontier(pending)
	if len(ordered) < 10 {
		t.Fatalf("scheduler returned only %d tasks", len(ordered))
	}
	hydration, pages, resources, noise, relative, inlineRelative := 0, 0, 0, -1, -1, -1
	for i, current := range ordered[:10] {
		if deferredRouteTask(current) {
			hydration++
		}
		if current.source == "a" {
			pages++
		}
		if resourceTask(current) {
			resources++
		}
		if current.url.Path == "/noise/route" {
			noise = i
		}
		if current.source == "inline-json:nuxt-data:relative" {
			relative = i
		}
		if current.source == "inline-script:relative" {
			inlineRelative = i
		}
	}
	if hydration != 2 || pages < 4 || resources < 4 || noise >= 0 || relative >= 0 || inlineRelative >= 0 {
		t.Fatalf("expected bounded hydration slots without displacing navigation/dependencies, and unscoped relative clues deferred: hydration=%d pages=%d resources=%d noise-index=%d hydration-relative-index=%d inline-relative-index=%d first-wave=%v", hydration, pages, resources, noise, relative, inlineRelative, taskOrder(ordered[:10]))
	}
}
