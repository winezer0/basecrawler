package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDynamicModuleDependenciesResumeEntry(t *testing.T) {
	for _, test := range []struct {
		name, prefix string
		budget       int
		missing      bool
		resource     int
	}{
		{"complete", "/app/", 0, false, 0}, {"renamed", "/renamed/", 0, false, 0},
		{"budget", "/app/", 4, false, 0}, {"missing", "/app/", 0, true, 0},
		{"resource-limit", "/app/", 0, false, 2}, {"resource-resume", "/app/", 0, false, 6},
	} {
		t.Run(test.name, func(t *testing.T) {
			var mu sync.Mutex
			counts := map[string]int{}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				counts[r.URL.Path]++
				mu.Unlock()
				w.Header().Set("Content-Type", "application/javascript")
				path := strings.TrimPrefix(r.URL.Path, test.prefix)
				switch path {
				case "":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, `<script src="entry.js"></script><script>(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push({otherChunks:["./entry.js"],runtimeModuleIds:[1]});</script>`)
				case "entry.js":
					fmt.Fprint(w, `(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push([document.currentScript,1,c=>{
const target=new URL(["chunk",12].join("-")+".js",location.href);
c.L([target.href,[],[]]).then(()=>c.i(2).run());}]);`)
				case "chunk-12.js", "chunk-13.js":
					if test.missing && path == "chunk-13.js" {
						http.NotFound(w, r)
						return
					}
					id, next := 2, 13
					if path == "chunk-13.js" {
						id, next = 3, 14
					}
					fmt.Fprintf(w, `(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push([document.currentScript,%d,c=>{
function run(){const target=new URL(["chunk",%d].join("-")+".js",location.href);return c.L([target.href,[],[]]).then(()=>c.i(%d).run());}c.s(["run",()=>run]);}]);`, id, next, id+1)
				case "chunk-14.js":
					fmt.Fprint(w, `(globalThis.TURBOPACK||(globalThis.TURBOPACK=[])).push([document.currentScript,4,c=>{
function run(){const target=new URL(["rsc","verified"].join("-"),location.href);target.searchParams.set("_rsc",["observed","token"].join("-"));fetch(new Request(target,{headers:new Headers([["Rsc","1"],["Next-Url",location.pathname]])}));}c.s(["run",()=>run]);}]);`)
				case "rsc-verified":
					if r.Header.Get("Rsc") != "1" || r.Header.Get("Next-Url") != test.prefix {
						t.Errorf("lost request context: %s %v", r.URL, r.Header)
					}
					w.Header().Set("Content-Type", "text/x-component")
					fmt.Fprintf(w, "0:{\"href\":%q}\n", test.prefix+"from-flight")
				case "from-flight":
					w.Header().Set("Content-Type", "text/html")
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			opts.Concurrency, opts.MaxDepth, opts.MaxURLs = 1, 4, test.budget
			opts.MaxResourceDepth = test.resource
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			start := time.Now()
			if _, err := c.Crawl(ctx, srv.URL+test.prefix); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			complete := c.Completion()
			if test.budget > 0 || test.missing || test.resource == 2 {
				if counts[test.prefix+"rsc-verified"] != 0 || complete.Complete {
					t.Fatalf("budget/missing dependency bypassed: %v %+v", counts, complete)
				}
			} else if counts[test.prefix+"rsc-verified"] != 1 || counts[test.prefix+"from-flight"] != 1 || !complete.Complete {
				t.Fatalf("resume failed: %v %+v", counts, complete)
			}
			for path, count := range counts {
				if count != 1 {
					t.Errorf("repeated HTTP request %s=%d", path, count)
				}
			}
			for _, reason := range complete.Reasons {
				if reason.Code == "analysis_failure" {
					t.Fatalf("dependency wait counted as analysis failure: %+v", complete)
				}
			}
			if test.budget > 0 && complete.RequestsAttempted > test.budget {
				t.Fatalf("request budget exceeded: %d", complete.RequestsAttempted)
			}
			t.Logf("requests=%d complete=%v elapsed=%s", complete.RequestsAttempted, complete.Complete, time.Since(start))
		})
	}
}

func TestModuleReplayStopsWithoutNewInput(t *testing.T) {
	opts := testNoProbeOptions()
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://example.test/entry.js")
	c.frontier.AddSeed(u)
	c.rememberModuleBody(u.String(), []byte(`export const routes=[];throw Error("count-once");`+strings.Repeat(" ", 80)), task{url: u})
	c.replayObservedModules(context.Background())
	other, _ := url.Parse("https://example.test/unrelated.js")
	c.rememberModuleBody(other.String(), []byte("const unrelated = true;"), task{url: other})
	c.replayObservedModules(context.Background())
	c.mu.Lock()
	replayed := len(c.moduleReplayed)
	c.mu.Unlock()
	c.completionMu.Lock()
	failures := c.completionReasons["analysis_failure"]
	c.completionMu.Unlock()
	if replayed != 1 || failures != 1 {
		t.Fatalf("entry repeated without new input: replayed=%d failures=%d", replayed, failures)
	}
}

func TestConsumedDependencyDoesNotTriggerReplay(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	u, _ := url.Parse("https://example.test/entry.js")
	dep, _ := url.Parse("https://example.test/dependency.js")
	c.frontier.AddSeed(u)
	c.rememberModuleBody(u.String(), []byte(`export const routes=[];throw Error("count-once");`+strings.Repeat(" ", 80)), task{url: u})
	c.rememberModuleBody(dep.String(), []byte(`const dependency=true;`), task{url: dep})
	c.replayObservedModules(context.Background())
	c.moduleWaiting[u.String()] = map[string]bool{dep.String(): true}
	c.replayObservedModules(context.Background())
	if c.completionReasons["analysis_failure"] != 1 {
		t.Fatalf("consumed input caused replay: %v", c.completionReasons)
	}
	newDep, _ := url.Parse("https://example.test/new.js")
	c.moduleWaiting[u.String()][newDep.String()] = true
	c.rememberModuleBody(newDep.String(), []byte(`const fresh=true;`), task{url: newDep})
	c.replayObservedModules(context.Background())
	if c.completionReasons["analysis_failure"] != 2 {
		t.Fatalf("new input did not resume entry: %v", c.completionReasons)
	}
}

func TestFinalResponseWaveIsConsumedWithoutAnotherHTTPWave(t *testing.T) {
	for _, mode := range []string{"finite", "new-target", "unbounded"} {
		t.Run(mode, func(t *testing.T) {
			var mu sync.Mutex
			counts := map[string]int{}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				counts[r.URL.String()]++
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"more":%t}`, mode == "unbounded" || r.URL.Query().Get("n") != "16")
			}))
			defer srv.Close()
			opts := testNoProbeOptions()
			opts.Concurrency, opts.MaxDepth = 1, 5
			opts.OnError = func(source string, err error) { t.Logf("runtime %s: %v", source, err) }
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			page, _ := url.Parse(srv.URL + "/")
			c.frontier.AddSeed(page)
			source := srv.URL + "/entry.js"
			entry, _ := url.Parse(source)
			last := ""
			if mode == "new-target" {
				last = `else fetch('/'+['com','pleted'].join(''))`
			}
			body := fmt.Sprintf(`export const routes=[];let n=0;function next(){fetch('/step?n='+ ++n).then(r=>r.json()).then(data=>{if(data.more){setTimeout(next,10)}%s})}setTimeout(next,10);`, last)
			c.rememberModuleBody(source, []byte(body), task{url: entry, documentURL: page, documentHTML: []byte(`<main></main>`)})
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			start := time.Now()
			c.resumeObservedModules(ctx)
			mu.Lock()
			defer mu.Unlock()
			if len(counts) != 16 || counts["/step?n=16"] != 1 || counts["/step?n=17"] != 0 || counts["/completed"] != 0 {
				t.Fatalf("HTTP wave boundary changed: %v revisions=%d/%d waits=%v errors=%v reasons=%v", counts, c.moduleExecutionRevision[source], c.moduleRevision, c.runtimeResponseWaiting, c.modulePendingErrors, c.completionReasons)
			}
			if c.completionReasons["execution_input_ready_not_replayed"] != 0 || c.moduleExecutionRevision[source] != c.moduleRevision {
				t.Fatalf("final response not consumed: revisions=%d/%d reasons=%v", c.moduleExecutionRevision[source], c.moduleRevision, c.completionReasons)
			}
			if mode == "finite" {
				if len(c.modulePendingErrors) != 0 || c.completionReasons["execution_replay_limit"] != 0 || len(c.pendingRequests) != 0 {
					t.Fatalf("finished chain reported incomplete: reasons=%v pending=%v errors=%v", c.completionReasons, c.pendingRequests, c.modulePendingErrors)
				}
			} else {
				want := srv.URL + "/step?n=17"
				if mode == "new-target" {
					want = srv.URL + "/completed"
				}
				found := false
				for _, request := range c.pendingRequests {
					found = found || request.URL == want
				}
				if !found || len(c.pendingRequests) != 1 || c.completionReasons["execution_replay_limit"] != 1 {
					t.Fatalf("new work hidden at boundary: want=%s reasons=%v pending=%v", want, c.completionReasons, c.pendingRequests)
				}
			}
			t.Logf("mode=%s requests=%d elapsed=%s", mode, len(counts), time.Since(start))
		})
	}
}
