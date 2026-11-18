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

func TestScriptRequestsUseDocumentNotScriptLocation(t *testing.T) {
	var mu sync.Mutex
	var received []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		received = append(received, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/apps/demo/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<base href="/assets/"><script src="bundle.js"></script><script>fetch(location.pathname+"inline.json")</script>`)
		case "/assets/bundle.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `function root(){return location.pathname.slice(0,location.pathname.indexOf("demo/"))};fetch(root()+"settings.json");fetch("relative.json");`)
		default:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{}`)
		}
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.MaxURLs = 12
	opts.MaxDepth = 3
	opts.Concurrency = 1
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err = c.Crawl(context.Background(), srv.URL+"/apps/demo/"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(received, " ")
	for _, want := range []string{"/apps/settings.json", "/assets/relative.json", "/apps/demo/inline.json"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %s: %v", want, received)
		}
	}
	if strings.Contains(joined, "/assets/settings.json") {
		t.Fatal("script path used as document.location")
	}
}
