package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestCSSSuffixFilterUsesURLPath(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want bool
	}{
		{name: "plain stylesheet", url: "/style.css", want: true},
		{name: "query and fragment", url: "/style.css?v=1#top", want: true},
		{name: "case insensitive", url: "/THEME.CSS?theme=dark", want: true},
		{name: "escaped path suffix", url: "/style%2Ecss?v=1", want: true},
		{name: "query contains css", url: "/api/theme?file=style.css", want: false},
		{name: "css is not final path extension", url: "/style.css/route", want: false},
		{name: "source map is not css suffix", url: "/style.css.map", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasCSSSuffix(tt.url); got != tt.want {
				t.Errorf("hasCSSSuffix(%q) = %v, want %v", tt.url, got, tt.want)
			}
		})
	}
}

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

func TestIconRequestsUseResourceLane(t *testing.T) {
	request := priorityTask("/favicon.ico", "link", false)
	request.kind = iconResourceKind
	if !resourceTask(request) {
		t.Fatal("icon request was not classified as a resource")
	}
}

func TestSeedCrawlsFetchDeclaredIcon(t *testing.T) {
	seen := make(map[string]int)
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<html><head><link rel="shortcut icon" href="/custom.ico"></head><body></body></html>`)
		case "/custom.ico":
			w.Header().Set("Content-Type", "image/x-icon")
			fmt.Fprint(w, "icon")
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	opts.MaxDepth = 1
	opts.MaxURLs = 10
	opts.Concurrency = 1
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	results, err := c.Crawl(context.Background(), srv.URL+"/")
	c.Close()
	if err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	if seen["/custom.ico"] != 1 || seen["/favicon.ico"] != 0 {
		t.Errorf("declared icon requests = %v", seen)
	}
	mu.Unlock()

	for _, result := range results {
		if result.URL == srv.URL+"/custom.ico" && result.StatusCode > 0 {
			if result.StatusCode != http.StatusOK || result.Source != "link" || result.Kind != iconResourceKind {
				t.Errorf("icon result = %+v", result)
			}
			return
		}
	}
	t.Errorf("missing icon result in %+v", results)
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
