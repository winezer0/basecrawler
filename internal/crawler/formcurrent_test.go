package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCurrentDocumentFormContractsSurviveVisitedURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<base href="/wrong/"><form action="" method="get"><input name="q"></form><form method="post"><input name="token"></form>`)
	}))
	defer srv.Close()
	opts := testNoProbeOptions()
	opts.MaxURLs = 1
	opts.Concurrency = 1
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	results, err := c.Crawl(context.Background(), srv.URL+"/search")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, r := range results {
		if r.Source == "form" && r.Confidence == "interface" {
			if !strings.HasPrefix(r.URL, srv.URL+"/search") || strings.Contains(r.URL, "/wrong/") {
				t.Fatalf("empty action used HTML base instead of document: %+v", r)
			}
			found[r.Method] = len(r.Params) == 1
		}
	}
	if !found["GET"] || !found["POST"] {
		t.Fatalf("lost form contracts: %+v", results)
	}
}
