package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestImportedTemplateInteractionFindsObservedAPI(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.Method+" "+r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<main id="target"></main><template id="card"><button data-key="observed">Load</button><script>globalThis.inertExecuted=true</script></template><script type="module" src="/entry.js"></script>`)
		case "/entry.js":
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, `export const routes=[];
const template=document.getElementById('card');
const fragment=document.importNode(template.content,true);fragment.querySelector('script').remove();
document.getElementById('target').appendChild(fragment);
if(globalThis.inertExecuted)throw Error('inert script executed');
const button=document.querySelector('button');button.onclick=()=>fetch('/api/'+button.dataset.key);`)
		case "/api/observed":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{}`)
		default:
			t.Errorf("unproven request: %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	o := testNoProbeOptions()
	o.FollowRobots, o.FollowSitemap, o.FollowLLMS = false, false, false
	o.Concurrency, o.MaxURLs = 1, 10
	c, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rows, err := c.Crawl(context.Background(), srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range rows {
		found = found || row.URL == srv.URL+"/api/observed" && row.StatusCode == http.StatusForbidden
	}
	mu.Lock()
	defer mu.Unlock()
	if !found || len(hits) != 3 || hits["GET /api/observed"] != 1 {
		t.Fatalf("found=%t requests=%v", found, hits)
	}
}
