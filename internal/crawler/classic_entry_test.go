package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClassicDocumentReplaysResponseDerivedURL(t *testing.T) {
	for _, name := range []string{"catalog", "inventory"} {
		t.Run(name, func(t *testing.T) {
			target := "/" + name + "-from-response"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/":
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprint(w, `<script src="/boot.js"></script>`)
				case "/boot.js":
					w.Header().Set("Content-Type", "application/javascript")
					fmt.Fprint(w, `fetch('/input').then(r=>r.json()).then(data=>fetch('/'+data.key));`)
				case "/input":
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprintf(w, `{"key":%q}`, name+"-from-response")
				default:
					w.Header().Set("Content-Type", "text/plain")
					fmt.Fprint(w, "done")
				}
			}))
			defer server.Close()
			opts := testNoProbeOptions()
			opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
			crawler, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer crawler.Close()
			rows, err := crawler.Crawl(context.Background(), server.URL)
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				if row.URL == server.URL+target && row.StatusCode == 200 && row.Source == "js-exec:request" {
					return
				}
			}
			t.Fatalf("response-derived runtime target was not requested: %+v", rows)
		})
	}
}
