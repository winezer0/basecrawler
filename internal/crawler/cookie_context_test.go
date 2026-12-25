package crawler

import (
	"context"
	"fmt"
	"github.com/winezer0/basecrawler/internal/routeexec"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDocumentCookieSnapshotDoesNotChangeNetworkState(t *testing.T) {
	for _, authored := range []bool{false, true} {
		t.Run(fmt.Sprint(authored), func(t *testing.T) {
			var mu sync.Mutex
			wire := map[string][]string{}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				wire[r.URL.Path] = append(wire[r.URL.Path], r.Header.Get("Cookie"))
				mu.Unlock()
				if r.URL.Path == "/" {
					w.Header().Set("Content-Type", "text/html")
					w.Header().Add("Set-Cookie", "visible=observed; Path=/; Max-Age=60")
					w.Header().Add("Set-Cookie", "hidden=secret; Path=/; HttpOnly")
					fmt.Fprint(w, `<script type="module" src="/main.js"></script>`)
				} else if r.URL.Path == "/main.js" {
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `if(document.cookie!=="visible=observed")throw Error("snapshot");document.cookie="local=simulated; Path=/";fetch(["/cookie",document.cookie.split("=")[0]].join("-"),{headers:{Cookie:document.cookie}});`)
				} else if r.URL.Path == "/cookie-visible" {
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{}`)
				} else {
					t.Errorf("unexpected URL: %s", r.URL)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			opts.Concurrency, opts.MaxURLs = 1, 10
			if authored {
				opts.Headers = http.Header{"Cookie": []string{"session=authored"}}
			}
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if _, err = c.Crawl(ctx, srv.URL+"/"); err != nil {
				t.Fatal(err)
			}
			if !authored && len(wire["/cookie-visible"]) != 1 {
				t.Fatalf("snapshot failed: %v, %+v", wire, c.Completion())
			}
			if authored && len(wire["/cookie-visible"]) != 0 {
				t.Fatalf("unknown authored Cookie promoted execution: %v", wire)
			}
			for _, values := range wire {
				for _, value := range values {
					if strings.Contains(value, "simulated") || strings.Contains(value, "observed") || strings.Contains(value, "secret") {
						t.Fatalf("VM state leaked: %q", value)
					}
					if authored && value != "session=authored" {
						t.Fatalf("configured Cookie altered: %q", value)
					}
				}
			}
			if authored {
				found := false
				for _, r := range c.Completion().Reasons {
					found = found || r.Code == "execution_cookie_unverified"
				}
				if !found {
					t.Fatal("missing unknown Cookie diagnostic")
				}
			}
		})
	}
}

func TestLaterCookieResponseInvalidatesDocumentSnapshot(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://example.test/")
	c.rememberModuleBody("https://example.test/#entry", []byte(`export const routes=[];`), task{documentURL: u, documentHTML: []byte(`<main></main>`), cookieContext: &routeexec.DocumentCookieContext{Known: true}, cookieRevision: 0})
	if got := c.moduleExecOptions("https://example.test/#entry"); got.DocumentCookies == nil || !got.DocumentCookies.Known {
		t.Fatal("known snapshot missing")
	}
	c.mu.Lock()
	c.cookieRevision++
	c.mu.Unlock()
	if got := c.moduleExecOptions("https://example.test/#entry"); got.DocumentCookies != nil {
		t.Fatal("stale snapshot reused after response cookie changed")
	}
}
