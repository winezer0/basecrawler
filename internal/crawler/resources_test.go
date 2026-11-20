package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestResourceDependenciesHaveIndependentBoundedDepth(t *testing.T) {
	for _, prefix := range []string{"/r/", "/packages/legacy/"} {
		for _, resourceLimit := range []int{0, 2} {
			var mu sync.Mutex
			seen := map[string]bool{}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				seen[r.URL.Path] = true
				mu.Unlock()
				w.Header().Set("Content-Type", "text/html")
				switch r.URL.Path {
				case "/":
					fmt.Fprint(w, `<a href="/page">page</a>`)
				case "/page":
					fmt.Fprintf(w, `<link rel="import" href="%sone.html">`, prefix)
				case prefix + "one.html":
					fmt.Fprintf(w, `<link rel="import" href="%stwo.html"><a href="/navigation-too-deep">no</a>`, prefix)
				case prefix + "two.html":
					fmt.Fprintf(w, `<link rel="import" href="%sone.html"><link rel="import" href="%sthree.html">`, prefix, prefix)
				default:
					t.Errorf("unexpected fetch: %s", r.URL.Path)
				}
			}))
			opts := testNoProbeOptions()
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			opts.MaxDepth = 1
			opts.MaxResourceDepth = resourceLimit
			opts.MaxURLs = 20
			opts.Concurrency = 1
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.Crawl(context.Background(), srv.URL)
			c.Close()
			srv.Close()
			if err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			if seen[prefix+"one.html"] != (resourceLimit > 0) || seen[prefix+"two.html"] != (resourceLimit > 0) || seen[prefix+"three.html"] || seen["/navigation-too-deep"] {
				t.Errorf("limit=%d requests=%v", resourceLimit, seen)
			}
			mu.Unlock()
			if resourceLimit > 0 {
				var limited bool
				for _, r := range c.Completion().Reasons {
					limited = limited || r.Code == "resource_depth_limit"
				}
				if !limited {
					t.Fatal("resource limit was hidden")
				}
			}
		}
	}
}

func TestCanonicalLinkIsNotAResourceDependency(t *testing.T) {
	r := priorityTask("/canonical", "link", false)
	r.kind = ""
	r.attribute = "href"
	if resourceTask(r) {
		t.Fatal("navigation rel treated as resource")
	}
	r.kind = "resource"
	if !resourceTask(r) {
		t.Fatal("explicit resource ignored")
	}
}

func TestMediaElementRequestsUseResourceLane(t *testing.T) {
	cases := []struct {
		source    string
		attribute string
		resource  bool
	}{
		{source: "img", attribute: "src", resource: true},
		{source: "img", attribute: "srcset", resource: true},
		{source: "source", attribute: "src", resource: true},
		{source: "video", attribute: "poster", resource: true},
		{source: "audio", attribute: "src", resource: true},
		{source: "track", attribute: "src", resource: true},
		{source: "body", attribute: "background", resource: true},
		{source: "a", attribute: "href", resource: false},
		{source: "iframe", attribute: "src", resource: false},
		{source: "link", attribute: "href", resource: false},
	}
	for _, tc := range cases {
		t.Run(tc.source+"/"+tc.attribute, func(t *testing.T) {
			task := priorityTask("/asset", tc.source, false)
			task.attribute = tc.attribute
			if got := resourceTask(task); got != tc.resource {
				t.Fatalf("resourceTask()=%v, want %v", got, tc.resource)
			}
		})
	}
}

func TestBroadNavigationFrontierReservesOnlyOneResourceSlot(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	var candidates []task
	for i := 0; i < 20; i++ {
		candidates = append(candidates, priorityTask(fmt.Sprintf("/docs/page-%02d", i), "a", false))
	}
	for i := 0; i < 20; i++ {
		image := priorityTask(fmt.Sprintf("/_next/image?asset=%02d", i), "img", false)
		image.attribute = "src"
		candidates = append(candidates, image)
	}

	ordered := c.fairFrontierWithHydrationSlots(candidates, 0)
	if len(ordered) < 5 {
		t.Fatalf("scheduler returned only %d tasks", len(ordered))
	}
	resources, pages := 0, 0
	for _, current := range ordered[:5] {
		if resourceTask(current) {
			resources++
		} else {
			pages++
		}
	}
	if resources != 1 || pages != 4 {
		t.Fatalf("broad navigation should receive four of five slots; got resources=%d pages=%d order=%v", resources, pages, taskOrder(ordered[:5]))
	}
}
