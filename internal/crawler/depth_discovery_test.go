package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestDepthBoundaryRecordsWithoutFollowing(t *testing.T) {
	for _, tc := range []struct {
		name, contentType, body, wantPath string
	}{
		{"html_base", "text/html", `<base href="/nested/"><a href="leaf">leaf</a><form method="POST" action="submit"><input name="name"></form><img src="/skip.png"><a href="https://outside.invalid/no">outside</a>`, "/nested/leaf"},
		{"javascript", "application/javascript", `fetch('/api/leaf'); fetch('/api/items/' + id, {method: 'POST'});`, "/api/leaf"},
		{"json", "application/json", `{"next":"/api/next"}`, "/api/next"},
		{"sourcemap", "application/json", `{"version":3,"sources":["api.ts"],"sourcesContent":["api.get('/api/from-map');"]}`, "/api/from-map"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var fetched []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				fetched = append(fetched, r.URL.Path)
				mu.Unlock()
				if r.URL.Path == "/" {
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, `<a href="/boundary">boundary</a>`)
					return
				}
				w.Header().Set("Content-Type", tc.contentType)
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			opts.MaxDepth, opts.Concurrency = 1, 1
			opts.FollowFormActions, opts.RouteExpand = true, true
			var discoveries []Result
			opts.OnDiscovery = func(r Result) { discoveries = append(discoveries, r) }
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			results, err := c.Crawl(context.Background(), srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			responses := 0
			for _, row := range results {
				if row.StatusCode > 0 {
					responses++
				} else if row.Error == "" && row.Confidence != "clue" && row.Confidence != "template" && row.Confidence != "interface" {
					t.Fatalf("unrequested result is not identified: %+v", row)
				}
			}
			if len(fetched) != 2 || responses != 2 {
				t.Fatalf("boundary triggered navigation or active results: fetched=%v results=%+v", fetched, results)
			}
			found := false
			foundStatic := false
			for _, row := range discoveries {
				if strings.Contains(row.URL, "outside.invalid") {
					t.Fatalf("scope policy bypassed: %+v", row)
				}
				if strings.HasSuffix(row.URL, "/skip.png") {
					foundStatic = true
				}
				if row.URL == srv.URL+tc.wantPath {
					found = true
					if row.Depth != 2 || row.StatusCode != 0 || row.Referer != srv.URL+"/boundary" {
						t.Fatalf("incorrect unrequested evidence: %+v", row)
					}
				}
			}
			if !found {
				t.Fatalf("missing boundary discovery %s: %+v", tc.wantPath, discoveries)
			}
			if tc.name == "html_base" && !foundStatic {
				t.Fatalf("static candidate missing from discovery evidence: %+v", discoveries)
			}
			for _, path := range fetched {
				if path == "/skip.png" {
					t.Fatal("static candidate should not be requested")
				}
			}
			if tc.name == "html_base" {
				foundForm := false
				for _, row := range discoveries {
					if row.URL == srv.URL+"/nested/submit" && row.Method == "POST" && len(row.Params) == 1 && row.Params[0] == "name" {
						foundForm = true
					}
				}
				if !foundForm {
					t.Fatalf("lost boundary form evidence: %+v", discoveries)
				}
			}
			completion := c.Completion()
			if completion.Complete || completion.RequestsAttempted != 2 {
				t.Fatalf("incorrect completion: %+v", completion)
			}
		})
	}
}
