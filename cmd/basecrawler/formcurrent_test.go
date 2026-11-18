package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestCurrentDocumentFormsAutomaticCLITestfill(t *testing.T) {
	var mu sync.Mutex
	counts := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			t.Errorf("wrong form target: %s", r.URL)
		}
		if r.Method == "POST" || r.URL.Query().Has("q") {
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			name := "q"
			if r.Method == "POST" {
				name = "token"
			}
			if r.Form.Get(name) == "" {
				t.Errorf("missing filled %s: %+v", name, r.Form)
			}
			mu.Lock()
			counts[r.Method]++
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"ok":true}`)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<base href="/wrong/"><form action="" method="get"><input name="q"></form><form method="post"><input name="token"></form>`)
	}))
	defer srv.Close()
	runMapCLI(t, srv.URL+"/search")
	mu.Lock()
	defer mu.Unlock()
	if counts["GET"] != 3 || counts["POST"] != 3 {
		t.Fatalf("default per-interface sends: %+v", counts)
	}
}
