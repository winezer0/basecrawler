package jsext_test

import (
	"testing"

	"github.com/winezer0/basecrawler/internal/jsext"
	"github.com/winezer0/basecrawler/internal/jsext/goja"
)

func TestCallURLWhitespaceAndNavigation(t *testing.T) {
	for name, extract := range map[string]func([]byte) ([]jsext.Request, error){"goja": goja.Extract} {
		t.Run(name, func(t *testing.T) {
			requests, err := extract([]byte(`client.post(" /api/orders/refund ", {q:"blue"}); a.Z.post("/api/refund ", data); $.ajax({url:" /api/config ",method:"POST"}); fetch("/api/file%20name"); fetch("/api/bad path"); window.open("/reports/", "_blank"); const xhr=new XMLHttpRequest();xhr.open("DELETE","/api/items/1"); const unused="/prefix/";`))
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"/api/orders/refund": "POST", "/api/refund": "POST", "/api/config": "POST", "/api/file%20name": "GET", "/reports/": "GET", "/api/items/1": "DELETE"}
			for _, r := range requests {
				if r.Evidence == jsext.EvidenceCall || r.Evidence == jsext.EvidenceNavigation {
					if method, ok := want[r.URL]; ok && method == r.Method {
						delete(want, r.URL)
					}
					if r.URL == "_blank" || r.URL == "/api/bad path" || r.URL == "/prefix/" {
						t.Errorf("invalid call target: %+v", r)
					}
				}
			}
			if len(want) > 0 {
				t.Fatalf("missing calls: %v, got %+v", want, requests)
			}
		})
	}
}
