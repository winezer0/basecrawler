package routeexec

import (
	"net/url"
	"testing"
)

func TestExecutedRequestsUseObservedDocumentLocation(t *testing.T) {
	source := []byte(`export const routes=[];
fetch("/api/context?hostname="+location.hostname+"&host="+location.host+"&port="+location.port+"&path="+location.pathname+"&search="+encodeURIComponent(location.search)+"&hash="+encodeURIComponent(location.hash)+"&protocol="+location.protocol+"&origin="+encodeURIComponent(location.origin));`)
	got, err := ExtractByExec(source, ExecOptions{
		SourceURL:    "https://example.test:4301/assets/app.js",
		DocumentURL:  "https://example.test:4301/items/item-01?view=full#selected",
		DocumentHTML: []byte(`<main></main>`),
	})
	if err != nil {
		t.Fatalf("ExtractByExec: %v", err)
	}
	if len(got.Requests) != 1 {
		t.Fatalf("captured requests = %+v, want one", got.Requests)
	}
	u, err := url.Parse(got.Requests[0].Raw)
	if err != nil {
		t.Fatalf("captured URL %q: %v", got.Requests[0].Raw, err)
	}
	query := u.Query()
	want := map[string]string{
		"hostname": "example.test", "host": "example.test:4301", "port": "4301",
		"path": "/items/item-01", "search": "?view=full", "hash": "#selected",
		"protocol": "https:", "origin": "https://example.test:4301",
	}
	for name, value := range want {
		if got := query.Get(name); got != value {
			t.Errorf("location.%s = %q, want %q", name, got, value)
		}
	}
}

func TestVirtualNavigationUpdatesLocationForFollowingCalls(t *testing.T) {
	source := []byte(`export const routes=[];
history.pushState({},"","/items/item-01?view=detail");
fetch("/api/context?path="+encodeURIComponent(location.pathname)+"&search="+encodeURIComponent(location.search));`)
	got, err := ExtractByExec(source, ExecOptions{
		SourceURL:    "https://example.test/assets/app.js",
		DocumentURL:  "https://example.test/",
		DocumentHTML: []byte(`<main></main>`),
	})
	if err != nil {
		t.Fatalf("ExtractByExec: %v", err)
	}
	var contextRequest *url.URL
	for _, request := range got.Requests {
		u, parseErr := url.Parse(request.Raw)
		if parseErr == nil && u.Path == "/api/context" {
			contextRequest = u
			break
		}
	}
	if contextRequest == nil {
		t.Fatalf("captured requests do not include context lookup: %+v", got.Requests)
	}
	if contextRequest.Query().Get("path") != "/items/item-01" || contextRequest.Query().Get("search") != "?view=detail" {
		t.Fatalf("context query = %q, want path and search from virtual navigation", contextRequest.RawQuery)
	}
}
