package treesitter

import (
	"testing"

	"github.com/winezer0/basecrawler/internal/jsext"
)

func TestAxiosCreateBaseURLIsAssociated(t *testing.T) {
	src := "const API_ROOT=\"/api/v2\"; const api=axios.create({baseURL:API_ROOT}); api.get(\"/users\",{params:{page:1}}); api.post(`/orders/${id}`,{name:\"x\"});"
	got, err := Extract([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"GET /api/v2/users": false, "POST /api/v2/orders/EXPR": false}
	for _, req := range got {
		key := req.Method + " " + req.URL
		if _, ok := want[key]; ok {
			want[key] = true
		}
		if key == "GET /api/v2/users" && (len(req.QueryParams) != 1 || req.QueryParams[0] != "page") {
			t.Errorf("GET query params = %v", req.QueryParams)
		}
		if key == "POST /api/v2/orders/EXPR" && req.Confidence != jsext.Template {
			t.Errorf("dynamic endpoint confidence = %q", req.Confidence)
		}
	}
	for key, found := range want {
		if !found {
			t.Errorf("missing request %q in %+v", key, got)
		}
	}
}

func TestUnknownAxiosBaseURLIsAClue(t *testing.T) {
	got, err := Extract([]byte(`const api=axios.create({baseURL:config.api}); api.get("/users");`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].URL != "/users" || got[0].Confidence != "clue" {
		t.Fatalf("unknown API base should not be treated as a confirmed origin: %+v", got)
	}
}

func TestURLLikeRejectsPropertyNamesAndSingleSegmentFolders(t *testing.T) {
	got, err := Extract([]byte(`Symbol("Comlink.endpoint"); Symbol.for("react.element"); t.te("nuxtSiteConfig.description"); t.t("nuxtSiteConfig.name"); client.get("Comlink.endpoint"); fetch("react.element"); fetch("Edge/"); fetch("/api/orders");`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("unexpected URL candidates: %+v", got)
	}
	seen := map[string]bool{}
	for _, req := range got {
		seen[req.URL] = true
	}
	if !seen["react.element"] || !seen["/api/orders"] {
		t.Fatalf("dotted fetch endpoint was dropped or property name leaked: %+v", got)
	}
}

func TestVirtualFilesystemPathsDoNotBecomeRequests(t *testing.T) {
	got, err := Extract([]byte(`fs.mkdir("/dev/shm"); fs.mkdev("/dev/tty"); fetch("/api/dev/shm"); fetch("/api/orders");`))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, req := range got {
		seen[req.URL] = true
	}
	if seen["/dev/shm"] || seen["/dev/tty"] || !seen["/api/orders"] || !seen["/api/dev/shm"] {
		t.Fatalf("filesystem path leaked or URL-sink request was lost: %+v", got)
	}
}
