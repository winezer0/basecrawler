package jsext_test

import (
	"testing"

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
	}{
		{
			name:       "root path with dynamic origin",
			source:     `fetch(new URL("/api/items", location.origin));`,
			wantURL:    "/api/items",
			confidence: jsext.Certain,
		},
		{
			name:       "relative path with static base",
			source:     `fetch(new URL("./search?q=x", "https://api.example/v1/"));`,
			wantURL:    "https://api.example/v1/search?q=x",
			confidence: jsext.Certain,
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
