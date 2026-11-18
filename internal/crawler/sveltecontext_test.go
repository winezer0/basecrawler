package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSvelteManifestPreservesPreRedirectDataRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/docs/svelte":
			http.Redirect(w, r, "/docs/svelte/overview", http.StatusTemporaryRedirect)
		case "/_app/immutable/entry/app.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `const d={"/docs/[topic]":[-16],"/(group)/playground":[7,[2]]},s=[0,2];export{d as dictionary,s as server_loads};`)
		default:
			if strings.Contains(r.URL.Path, "/__data.json") {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"type":"data","nodes":[]}`)
				return
			}
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script>__sveltekit_example={};import('/_app/immutable/entry/app.js');</script>`)
		}
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.MaxDepth = 2
	opts.MaxURLs = 12
	opts.Concurrency = 1
	var found bool
	opts.OnDiscovery = func(r Result) {
		if strings.HasSuffix(r.URL, "/docs/svelte/__data.json?x-sveltekit-invalidated=01") {
			found = true
		}
	}
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Crawl(context.Background(), srv.URL+"/docs/svelte"); err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("lost original navigation path after SSR redirect")
	}
}
