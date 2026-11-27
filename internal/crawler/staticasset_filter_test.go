package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCrawlerFiltersCSSBeforeRequestButKeepsDiscovery(t *testing.T) {
	var (
		cssRequests       atomic.Int32
		cssMapRequests    atomic.Int32
		jsMapRequests     atomic.Int32
		imageRequests     atomic.Int32
		audioRequests     atomic.Int32
		fontRequests      atomic.Int32
		jsonAPIRequests   atomic.Int32
		cssAPIRequests    atomic.Int32
		jsAPIRequests     atomic.Int32
		mapModuleRequests atomic.Int32
		mapAPIRequests    atomic.Int32
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><head>
			<link rel="stylesheet" href="/style.css?v=1">
			<script src="/app.js"></script>
		</head><body>
			<img src="/logo.PNG?size=2">
			<a href="/audio.mp3?download=1">audio</a>
			<a href="/api/data.json">API JSON</a>
		</body></html>`)
	})
	mux.HandleFunc("/style.css", func(w http.ResponseWriter, r *http.Request) {
		cssRequests.Add(1)
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		fmt.Fprint(w, `.bg{background:url('/images/bg.png')}
@font-face{font-family:test;src:url('/font.woff2')}
/*# sourceMappingURL=/style.css.map */`)
	})
	mux.HandleFunc("/style.css.map", func(w http.ResponseWriter, r *http.Request) {
		cssMapRequests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"version":3,"sources":["webpack:///api/css-derived"],"names":[],"mappings":""}`)
	})
	mux.HandleFunc("/app.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		fmt.Fprint(w, "//# sourceMappingURL=/app.js.map")
	})
	mux.HandleFunc("/app.js.map", func(w http.ResponseWriter, r *http.Request) {
		jsMapRequests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		sourceContent := `import DOMAPI from "../src/DOMAPI"; import("../src/Events"); fetch("/api/source-map-api");`
		fmt.Fprintf(w, `{"version":3,"sources":["webpack:///api/js-derived","webpack:///src/app.js"],"sourcesContent":[null,%q],"names":[],"mappings":""}`, sourceContent)
	})
	mux.HandleFunc("/src/DOMAPI", func(w http.ResponseWriter, r *http.Request) { mapModuleRequests.Add(1) })
	mux.HandleFunc("/src/Events", func(w http.ResponseWriter, r *http.Request) { mapModuleRequests.Add(1) })
	mux.HandleFunc("/api/source-map-api", func(w http.ResponseWriter, r *http.Request) {
		mapAPIRequests.Add(1)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "source map API endpoint")
	})
	mux.HandleFunc("/logo.PNG", func(w http.ResponseWriter, r *http.Request) {
		imageRequests.Add(1)
	})
	mux.HandleFunc("/audio.mp3", func(w http.ResponseWriter, r *http.Request) {
		audioRequests.Add(1)
	})
	mux.HandleFunc("/font.woff2", func(w http.ResponseWriter, r *http.Request) {
		fontRequests.Add(1)
	})
	mux.HandleFunc("/api/data.json", func(w http.ResponseWriter, r *http.Request) {
		jsonAPIRequests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	})
	mux.HandleFunc("/api/css-derived", func(w http.ResponseWriter, r *http.Request) {
		cssAPIRequests.Add(1)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "css source map route")
	})
	mux.HandleFunc("/api/js-derived", func(w http.ResponseWriter, r *http.Request) {
		jsAPIRequests.Add(1)
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "js source map route")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.MaxDepth = 4
	opts.Timeout = 5 * time.Second
	var discoveries []Result
	opts.OnDiscovery = func(r Result) { discoveries = append(discoveries, r) }
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	results, err := c.Crawl(ctx, srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}

	for name, count := range map[string]int32{
		"stylesheet":                  cssRequests.Load(),
		"CSS source map":              cssMapRequests.Load(),
		"JS source map":               jsMapRequests.Load(),
		"image":                       imageRequests.Load(),
		"audio":                       audioRequests.Load(),
		"font":                        fontRequests.Load(),
		"JSON API":                    jsonAPIRequests.Load(),
		"CSS map endpoint":            cssAPIRequests.Load(),
		"JS map endpoint":             jsAPIRequests.Load(),
		"embedded map API endpoint":   mapAPIRequests.Load(),
		"embedded map module imports": mapModuleRequests.Load(),
	} {
		switch name {
		case "JS source map", "JSON API", "JS map endpoint", "embedded map API endpoint":
			if count == 0 {
				t.Errorf("%s was not reached", name)
			}
		case "stylesheet", "CSS source map", "CSS map endpoint":
			if count != 0 {
				t.Errorf("%s should be filtered before request, got %d requests", name, count)
			}
		case "embedded map module imports":
			if count != 0 {
				t.Errorf("source-map source imports should not be fetched as deployed chunks, got %d requests", count)
			}
		default:
			if count != 0 {
				t.Errorf("%s should be filtered before fetch, got %d requests", name, count)
			}
		}
	}

	var gotURLs []string
	for _, result := range results {
		gotURLs = append(gotURLs, result.URL)
	}
	for _, got := range gotURLs {
		u, err := url.Parse(got)
		if err != nil {
			t.Fatalf("parse result URL %q: %v", got, err)
		}
		for _, filtered := range []string{"/style.css", "/style.css.map", "/logo.PNG", "/audio.mp3", "/font.woff2", "/images/bg.png", "/src/DOMAPI", "/src/Events"} {
			if u.Path == filtered {
				t.Errorf("filtered resource %q appeared in results: %s", filtered, got)
			}
		}
	}
	for _, kept := range []string{"/app.js.map", "/api/data.json", "/api/js-derived", "/api/source-map-api"} {
		found := false
		for _, got := range gotURLs {
			if strings.Contains(got, kept) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected source map/API result %q, got %v", kept, gotURLs)
		}
	}
	foundCSSDiscovery := false
	foundImageDiscovery := false
	for _, discovery := range discoveries {
		if strings.HasSuffix(discovery.URL, "/style.css?v=1") && discovery.Source == "link" {
			foundCSSDiscovery = true
		}
		if strings.HasSuffix(discovery.URL, "/logo.PNG?size=2") {
			foundImageDiscovery = true
		}
	}
	if !foundCSSDiscovery {
		t.Errorf("stylesheet candidate should remain in discovery records: %#v", discoveries)
	}
	if !foundImageDiscovery {
		t.Errorf("static image candidate should remain in discovery records: %#v", discoveries)
	}
}

func TestCSSSuffixSuppressesResultsRegardlessOfContentType(t *testing.T) {
	tests := []struct {
		name        string
		url         string
		contentType string
		err         string
		want        bool
	}{
		{name: "stylesheet with query and HTML content type", url: "https://example.test/site.css?v=3", contentType: "text/html; charset=utf-8", want: true},
		{name: "stylesheet with error", url: "https://example.test/site.css", err: "request failed", want: true},
		{name: "CSS mentioned in query", url: "https://example.test/api/theme?file=site.css", contentType: "application/json", want: false},
		{name: "source map suffix", url: "https://example.test/site.css.map", contentType: "application/json", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shouldSuppressResult(Result{URL: tt.url, ContentType: tt.contentType, Error: tt.err})
			if got != tt.want {
				t.Errorf("shouldSuppressResult(%q) = %v, want %v", tt.url, got, tt.want)
			}
		})
	}
}

func TestStaticAssetsDoNotConsumeMaxSeen(t *testing.T) {
	var (
		imageRequests atomic.Int32
		audioRequests atomic.Int32
		fontRequests  atomic.Int32
		apiRequests   atomic.Int32
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<html><body>
			<img src="/logo.png">
			<a href="/audio.mp3">audio</a>
			<a href="/font.woff2">font</a>
			<a href="/api/keep">api</a>
		</body></html>`)
	})
	mux.HandleFunc("/logo.png", func(w http.ResponseWriter, r *http.Request) { imageRequests.Add(1) })
	mux.HandleFunc("/audio.mp3", func(w http.ResponseWriter, r *http.Request) { audioRequests.Add(1) })
	mux.HandleFunc("/font.woff2", func(w http.ResponseWriter, r *http.Request) { fontRequests.Add(1) })
	mux.HandleFunc("/api/keep", func(w http.ResponseWriter, r *http.Request) {
		apiRequests.Add(1)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, "api")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.MaxDepth = 1
	opts.MaxSeen = 2 // seed + one API candidate; static URLs must not consume this quota.
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	results, err := c.Crawl(ctx, srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	if apiRequests.Load() != 1 {
		t.Fatalf("API endpoint requests = %d, want 1 (static URLs must not exhaust MaxSeen)", apiRequests.Load())
	}
	for _, result := range results {
		if strings.HasSuffix(result.URL, "/api/keep") {
			return
		}
	}
	t.Fatalf("API endpoint was fetched but missing from results: %#v", results)
}

func TestSitemapStaticAssetsDoNotConsumeMaxSeen(t *testing.T) {
	var (
		baseURL       string
		imageRequests atomic.Int32
		fontRequests  atomic.Int32
		apiRequests   atomic.Int32
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, "seed")
	})
	mux.HandleFunc("/sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprintf(w, `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
			<url><loc>%s/logo.png</loc></url>
			<url><loc>%s/font.woff2</loc></url>
			<url><loc>%s/api/keep</loc></url>
		</urlset>`, baseURL, baseURL, baseURL)
	})
	mux.HandleFunc("/logo.png", func(w http.ResponseWriter, r *http.Request) { imageRequests.Add(1) })
	mux.HandleFunc("/font.woff2", func(w http.ResponseWriter, r *http.Request) { fontRequests.Add(1) })
	mux.HandleFunc("/api/keep", func(w http.ResponseWriter, r *http.Request) {
		apiRequests.Add(1)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, "api")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	baseURL = srv.URL

	opts := testNoProbeOptions()
	opts.FollowSitemap = true
	opts.MaxDepth = 1
	opts.MaxSeen = 2 // seed + API candidate; sitemap assets must not consume this quota.
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	results, err := c.Crawl(ctx, srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	if apiRequests.Load() != 1 {
		t.Fatalf("sitemap API endpoint requests = %d, want 1", apiRequests.Load())
	}
	if imageRequests.Load() != 0 || fontRequests.Load() != 0 {
		t.Fatalf("sitemap static requests: image=%d font=%d, want both filtered", imageRequests.Load(), fontRequests.Load())
	}
	for _, result := range results {
		if strings.HasSuffix(result.URL, "/api/keep") {
			return
		}
	}
	t.Fatalf("sitemap API endpoint was fetched but missing from results: %#v", results)
}
