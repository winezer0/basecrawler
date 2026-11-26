package jsext_test

import (
	"testing"

	"github.com/winezer0/basecrawler/internal/jsast"
	"github.com/winezer0/basecrawler/internal/jsext"
	"github.com/winezer0/basecrawler/internal/jsext/goja"
	"github.com/winezer0/basecrawler/internal/jsext/treesitter"
)

func TestExtractsFetchURLConstructor(t *testing.T) {
	engines := []struct {
		name  string
		parse jsext.Engine
	}{
		{name: "goja", parse: goja.Extract},
		{name: "treesitter", parse: treesitter.Extract},
	}
	cases := []struct {
		name       string
		source     string
		wantURL    string
		confidence string
		wantParams []string
	}{
		{
			name:       "root path with dynamic origin",
			source:     `fetch(new URL("/api/items?q=1", location.origin));`,
			wantURL:    "/api/items?q=1",
			confidence: jsext.Certain,
			wantParams: []string{"q"},
		},
		{
			name:       "relative path with static base",
			source:     `fetch(new URL("./search?q=x", "https://api.example/v1/"));`,
			wantURL:    "https://api.example/v1/search?q=x",
			confidence: jsext.Certain,
			wantParams: []string{"q"},
		},
		{
			name:       "dynamic path with dynamic origin",
			source:     `fetch(new URL("/api/" + tenant, location.origin));`,
			wantURL:    "/api/EXPR",
			confidence: jsext.Template,
		},
		{
			name:       "URL object stored in a constant",
			source:     `const target = new URL("/api/items", location.origin); fetch(target);`,
			wantURL:    "/api/items",
			confidence: jsext.Certain,
		},
	}

	for _, engine := range engines {
		t.Run(engine.name, func(t *testing.T) {
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					requests, err := engine.parse([]byte(tc.source))
					if err != nil {
						t.Fatal(err)
					}
					for _, request := range requests {
						if request.URL != tc.wantURL || request.Evidence != jsext.EvidenceCall {
							continue
						}
						if request.Method != "GET" {
							t.Fatalf("request method = %q, want GET: %+v", request.Method, request)
						}
						if request.Confidence != tc.confidence {
							t.Fatalf("request confidence = %q, want %q: %+v", request.Confidence, tc.confidence, request)
						}
						if len(request.QueryParams) != len(tc.wantParams) {
							t.Fatalf("query params = %v, want %v", request.QueryParams, tc.wantParams)
						}
						for i := range tc.wantParams {
							if request.QueryParams[i] != tc.wantParams[i] {
								t.Fatalf("query params = %v, want %v", request.QueryParams, tc.wantParams)
							}
						}
						return
					}
					t.Fatalf("missing request-call for %q in %+v", tc.wantURL, requests)
				})
			}
		})
	}
}

func TestURLConstructorWithoutRequestIsNotPromotedToCall(t *testing.T) {
	engines := []struct {
		name  string
		parse jsext.Engine
	}{
		{name: "goja", parse: goja.Extract},
		{name: "treesitter", parse: treesitter.Extract},
	}
	source := []byte(`const target = new URL("/api/config", location.origin); console.log(target);`)
	for _, engine := range engines {
		t.Run(engine.name, func(t *testing.T) {
			requests, err := engine.parse(source)
			if err != nil {
				t.Fatal(err)
			}
			for _, request := range requests {
				if request.URL == "/api/config" && request.Evidence == jsext.EvidenceCall {
					t.Fatalf("URL construction alone was promoted to a request: %+v", request)
				}
			}
		})
	}
}

func TestAutoAdapterIncludesURLConstructorRequest(t *testing.T) {
	requests, parsed := jsast.Auto(`fetch(new URL("/api/items?q=1", location.origin));`)
	if !parsed {
		t.Fatal("URL constructor source was not parsed")
	}
	for _, request := range requests {
		if request.Raw == "/api/items?q=1" && request.Method == "GET" && request.Evidence == jsext.EvidenceCall && len(request.Params) == 1 && request.Params[0] == "q" {
			return
		}
	}
	t.Fatalf("adapter omitted the URL constructor request: %+v", requests)
}

func TestNavigationSourcesHaveGETMethodAndEvidence(t *testing.T) {
	engines := []struct {
		name  string
		parse jsext.Engine
	}{
		{name: "goja", parse: goja.Extract},
		{name: "treesitter", parse: treesitter.Extract},
	}
	source := []byte(`document.location = "/login?next=" + target; window.open("/report.pdf");`)
	want := map[string][]string{
		"/login?next=EXPR": {"next"},
		"/report.pdf":      nil,
	}
	for _, engine := range engines {
		t.Run(engine.name, func(t *testing.T) {
			requests, err := engine.parse(source)
			if err != nil {
				t.Fatal(err)
			}
			for raw, params := range want {
				found := false
				for _, request := range requests {
					if request.URL != raw || request.Evidence != jsext.EvidenceNavigation {
						continue
					}
					if request.Method != "GET" {
						t.Fatalf("navigation method for %q = %q, want GET", raw, request.Method)
					}
					if len(request.QueryParams) != len(params) {
						t.Fatalf("navigation params for %q = %v, want %v", raw, request.QueryParams, params)
					}
					found = true
					break
				}
				if !found {
					t.Fatalf("missing navigation request %q in %+v", raw, requests)
				}
			}
		})
	}
}

func TestAjaxWithoutMethodDefaultsToGET(t *testing.T) {
	engines := []struct {
		name  string
		parse jsext.Engine
	}{
		{name: "goja", parse: goja.Extract},
		{name: "treesitter", parse: treesitter.Extract},
	}
	for _, engine := range engines {
		t.Run(engine.name, func(t *testing.T) {
			requests, err := engine.parse([]byte(`$.ajax({url:"/api/list?page=1", data:{filter:"new"}});`))
			if err != nil {
				t.Fatal(err)
			}
			for _, request := range requests {
				if request.URL == "/api/list?page=1" && request.Evidence == jsext.EvidenceCall {
					if request.Method != "GET" {
						t.Fatalf("ajax default method = %q, want GET", request.Method)
					}
					if len(request.QueryParams) != 2 || request.QueryParams[0] != "page" || request.QueryParams[1] != "filter" {
						t.Fatalf("ajax query params = %v, want [page filter]", request.QueryParams)
					}
					if len(request.BodyParams) != 0 {
						t.Fatalf("GET ajax body params = %v, want none", request.BodyParams)
					}
					return
				}
			}
			t.Fatalf("missing ajax request-call: %+v", requests)
		})
	}
}
