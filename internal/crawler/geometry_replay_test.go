package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestObservedPercentageAndFlexSendComputedTargetOnce(t *testing.T) {
	for _, test := range []struct{ name, markup, css, assert string }{
		{"percentage", `<div class="first"><div class="inside"></div></div><div id="target" data-left="measured" data-right="target"></div>`, `#layout{display:grid;width:280px;grid-template-columns:auto 1fr;column-gap:10px;grid-template-rows:20px}.first{width:50%;height:20px}.inside{width:80px}`, `r.x===90&&r.width===190`},
		{"flex-freeze", `<div class="first"></div><div id="target" data-left="measured" data-right="target"></div>`, `#layout{display:flex;width:300px}.first{width:200px;min-width:180px;height:20px}#target{width:200px;min-width:0;height:20px}`, `r.x===180&&r.width===120`},
		{"flex-alignment", `<div class="first"></div><div id="target" data-left="measured" data-right="target"></div>`, `#layout{display:flex;width:300px;height:100px;justify-content:space-between;align-items:center}.first,#target{width:50px;height:20px}`, `r.x===250&&r.y===40&&r.height===20`},
	} {
		for _, prefix := range []string{"/application/", "/different-base/"} {
			t.Run(test.name+prefix, func(t *testing.T) {
				var mu sync.Mutex
				counts := map[string]int{}
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					mu.Lock()
					counts[r.URL.Path]++
					mu.Unlock()
					switch r.URL.Path {
					case prefix:
						w.Header().Set("Content-Type", "text/html")
						fmt.Fprintf(w, `<link rel="stylesheet" href="theme"><main id="layout">%s</main><script src="entry.js"></script><script>globalThis.TURBOPACK=[];TURBOPACK.push({otherChunks:["./entry.js"],runtimeModuleIds:[1]});</script>`, test.markup)
					case prefix + "theme":
						w.Header().Set("Content-Type", "text/css")
						fmt.Fprint(w, `body{margin:0}`+test.css)
					case prefix + "entry.js":
						w.Header().Set("Content-Type", "application/javascript")
						fmt.Fprint(w, `TURBOPACK.push(["entry.js",1,c=>{setTimeout(()=>{const target=document.getElementById('target'),r=target.getBoundingClientRect();if(!(`+test.assert+`))throw Error(JSON.stringify(r));fetch(new URL(target.getAttribute('data-left')+'-'+target.getAttribute('data-right'),document.baseURI));},0);}]);`)
					case prefix + "measured-target":
						fmt.Fprint(w, "done")
					default:
						http.NotFound(w, r)
					}
				}))
				defer server.Close()
				opts := testNoProbeOptions()
				opts.FollowRobots = false
				opts.FollowSitemap = false
				opts.FollowLLMS = false
				opts.Concurrency = 1
				opts.MaxDepth = 5
				crawler, err := New(opts)
				if err != nil {
					t.Fatal(err)
				}
				defer crawler.Close()
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				started := time.Now()
				if _, err = crawler.Crawl(ctx, server.URL+prefix); err != nil {
					t.Fatal(err)
				}
				mu.Lock()
				defer mu.Unlock()
				if len(counts) != 4 || counts[prefix+"measured-target"] != 1 {
					t.Fatalf("requests=%v", counts)
				}
				for path, count := range counts {
					if count != 1 {
						t.Errorf("duplicate request %s=%d", path, count)
					}
				}
				if crawler.completionReasons["execution_dependency_unavailable"] > 0 || crawler.completionReasons["execution_pending_input"] > 0 {
					t.Fatalf("resolved layout still pending: %v", crawler.completionReasons)
				}
				t.Logf("requests=%d elapsed=%s", len(counts), time.Since(started))
			})
		}
	}
}

func TestObservedSVGGuardSendsComputedTargetOnce(t *testing.T) {
	for _, prefix := range []string{"/application/", "/moved/"} {
		t.Run(prefix, func(t *testing.T) {
			var mu sync.Mutex
			counts := map[string]int{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				counts[r.URL.Path]++
				mu.Unlock()
				switch r.URL.Path {
				case prefix:
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, `<svg id="root" class="original" data-label="verified"><path id="path"></path></svg><script src="entry.js"></script><script>globalThis.TURBOPACK=[];TURBOPACK.push({otherChunks:["./entry.js"],runtimeModuleIds:[1]});</script>`)
				case prefix + "entry.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `TURBOPACK.push(["entry.js",1,c=>{const root=document.getElementById('root'),path=document.getElementById('path');function guard(value){return value instanceof HTMLElement||value instanceof SVGElement;}if(guard(null)||!guard(root)||root instanceof HTMLElement||path.ownerSVGElement!==root)throw Error('SVG guard');root.classList.add('active');if(root.className.baseVal!=='original active')throw Error('SVG class');fetch(new URL(root.getAttribute('data-label')+'-'+path.localName,document.baseURI));}]);`)
				case prefix + "verified-path":
					fmt.Fprint(w, "done")
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots = false
			opts.FollowSitemap = false
			opts.FollowLLMS = false
			opts.Concurrency = 1
			opts.MaxDepth = 5
			crawler, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer crawler.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			started := time.Now()
			if _, err = crawler.Crawl(ctx, server.URL+prefix); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(counts) != 3 || counts[prefix+"verified-path"] != 1 {
				t.Fatalf("requests=%v", counts)
			}
			for path, count := range counts {
				if count != 1 {
					t.Errorf("duplicate request %s=%d", path, count)
				}
			}
			t.Logf("requests=%d elapsed=%s", len(counts), time.Since(started))
		})
	}
}
