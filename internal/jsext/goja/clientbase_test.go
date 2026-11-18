package goja

import (
	"strings"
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
	got, err := Extract([]byte(`Symbol("Comlink.endpoint"); globalThis.Symbol("nuxtSiteConfig.name"); Symbol.for("react.element"); t.te("nuxtSiteConfig.description"); t.t("nuxtSiteConfig.name"); client.get("Comlink.endpoint"); client.Symbol("/api/symbol"); fetch("react.element"); fetch("Edge/"); fetch("/api/orders");`))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, req := range got {
		seen[req.URL] = true
	}
	for _, want := range []string{"react.element", "/api/symbol", "/api/orders"} {
		if !seen[want] {
			t.Errorf("valid URL candidate %q was lost: %+v", want, got)
		}
	}
	if seen["Comlink.endpoint"] || seen["nuxtSiteConfig.name"] || seen["nuxtSiteConfig.description"] {
		t.Errorf("Symbol or translation key leaked as URL: %+v", got)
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

func TestObjectLiteralEvidenceFiltersSourceExamples(t *testing.T) {
	got, err := Extract([]byte(`const links={label:"/src/App.js", href:"/docs/guide"}; fetch("/api/orders");`))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]jsext.Request{}
	for _, req := range got {
		seen[req.URL] = req
	}
	if _, ok := seen["/src/App.js"]; ok {
		t.Fatalf("unrelated source example leaked: %+v", got)
	}
	if req, ok := seen["/docs/guide"]; !ok || req.Evidence != jsext.EvidenceLiteral {
		t.Errorf("URL-bearing field should be retained as literal evidence: %+v", got)
	}
	if req, ok := seen["/api/orders"]; !ok || req.Evidence != jsext.EvidenceCall {
		t.Errorf("recognized network sink should carry call evidence: %+v", got)
	}
}

func TestRecognizedCallEvidenceFiltersReactSourceHelpers(t *testing.T) {
	src := []byte(`const appFile="/src/App.js", styles="/src/styles.css";
const files=[appFile,styles];
function renderExample(file, source) { return {file, source}; }
renderExample("src/ShowRenderedHTML.js", "export default function ShowRenderedHTML() {}" );
fetch("/api/orders");
axios.get("/api/users");
const xhr=new XMLHttpRequest(); xhr.open("DELETE", "/api/users/9");
window.open("/help"); router.push("/guide");`)
	got, err := Extract(src)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]jsext.Request{}
	for _, req := range got {
		if strings.Contains(req.URL, "ShowRenderedHTML") && req.Evidence == jsext.EvidenceCall {
			t.Fatalf("source-rendering helper was mistaken for a network call: %+v", req)
		}
		if req.Evidence == jsext.EvidenceCall || req.Evidence == jsext.EvidenceNavigation {
			seen[req.URL] = req
		}
	}
	for raw, evidence := range map[string]string{
		"/api/orders":  jsext.EvidenceCall,
		"/api/users":   jsext.EvidenceCall,
		"/api/users/9": jsext.EvidenceCall,
		"/help":        jsext.EvidenceNavigation,
		"/guide":       jsext.EvidenceNavigation,
	} {
		if req, ok := seen[raw]; !ok || req.Evidence != evidence {
			t.Errorf("recognized URL %q evidence = %+v, want %q; all=%+v", raw, req, evidence, got)
		}
	}
}
