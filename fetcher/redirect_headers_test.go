package fetcher

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
)

func TestRedirectCredentialsRemainSameOriginOnly(t *testing.T) {
	for _, code := range []int{302, 307, 308} {
		for _, cross := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/cross=%t", code, cross), func(t *testing.T) {
				var mu sync.Mutex
				var seen []http.Header
				var source *httptest.Server
				destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					mu.Lock()
					seen = append(seen, r.Header.Clone())
					mu.Unlock()
					http.Redirect(w, r, source.URL+"/final", code)
				}))
				defer destination.Close()
				source = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					mu.Lock()
					seen = append(seen, r.Header.Clone())
					mu.Unlock()
					if r.URL.Path == "/start" {
						target := "/final"
						if cross {
							target = destination.URL + "/receive"
						}
						http.Redirect(w, r, target, code)
						return
					}
					fmt.Fprint(w, "ok")
				}))
				defer source.Close()
				configured := http.Header{"authorization": {"Bearer configured"}, "cookie": {"session=local"}, "Cookie2": {"legacy=local"}, "Proxy-Authorization": {"Basic local"}, "X-Trace": {"keep"}}
				f, err := New(Options{Headers: configured})
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				u, _ := url.Parse(source.URL + "/start")
				res, err := f.Send(context.Background(), Request{URL: u, Headers: map[string]string{"Authorization": "Bearer actual"}})
				if err != nil || res.StatusCode != 200 {
					t.Fatalf("res=%+v err=%v", res, err)
				}
				mu.Lock()
				defer mu.Unlock()
				if seen[0].Get("Authorization") != "Bearer actual" {
					t.Fatalf("request override lost: %v", seen[0])
				}
				for i, h := range seen {
					if h.Get("X-Trace") != "keep" {
						t.Fatalf("non-sensitive header lost: %v", h)
					}
					for _, key := range []string{"Authorization", "Cookie", "Cookie2", "Proxy-Authorization"} {
						if cross && i > 0 && h.Get(key) != "" {
							t.Errorf("credential restored or forwarded at hop %d: %s=%q", i, key, h.Get(key))
						}
						if !cross && h.Get(key) == "" {
							t.Errorf("same-origin credential lost: %s", key)
						}
					}
				}
				if configured["authorization"][0] != "Bearer configured" || configured["cookie"][0] != "session=local" {
					t.Fatal("caller headers mutated")
				}
			})
		}
	}
}

func TestSameHTTPOrigin(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"http://Example.test/a", "http://example.test:80/b", true},
		{"https://example.test/a", "https://example.test:443/b", true},
		{"http://example.test/a", "https://example.test/b", false},
		{"http://example.test:8080", "http://example.test:8081", false},
		{"http://example.test", "http://sub.example.test", false},
	} {
		t.Run(tc.a+" -> "+tc.b, func(t *testing.T) {
			a, _ := url.Parse(tc.a)
			b, _ := url.Parse(tc.b)
			if got := sameHTTPOrigin(a, b); got != tc.want {
				t.Fatalf("got %t, want %t", got, tc.want)
			}
		})
	}
}

func TestRedirectAllowedPreservesDeniedResponse(t *testing.T) {
	for _, code := range []int{302, 307, 308} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			var called, destinationHits int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/start" {
					http.Redirect(w, r, "/blocked", code)
					return
				}
				destinationHits++
			}))
			defer srv.Close()
			f, err := New(Options{RedirectAllowed: func(from, target *url.URL) bool {
				called++
				if from.Path != "/start" || target.String() != srv.URL+"/blocked" {
					t.Errorf("unexpected redirect: %s -> %s", from, target)
				}
				return false
			}})
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			u, _ := url.Parse(srv.URL + "/start")
			res, err := f.Get(context.Background(), u, "")
			if err != nil || res == nil {
				t.Fatalf("response=%+v err=%v", res, err)
			}
			if called != 1 || destinationHits != 0 || res.StatusCode != code || res.URL.String() != u.String() ||
				res.Header.Get("Location") != "/blocked" || len(res.Redirects) != 1 || res.Redirects[0] != srv.URL+"/blocked" {
				t.Fatalf("guard=%d hits=%d response=%+v", called, destinationHits, res)
			}
		})
	}
}

func TestRedirectSchemeChangeCredentialsAndMethod(t *testing.T) {
	for _, upgrade := range []bool{false, true} {
		for _, code := range []int{301, 303, 307, 308} {
			t.Run(fmt.Sprintf("upgrade=%t/code=%d", upgrade, code), func(t *testing.T) {
				type observed struct {
					method, body string
					headers      http.Header
				}
				seen := make(chan observed, 1)
				handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					body, err := io.ReadAll(r.Body)
					if err != nil {
						t.Error(err)
					}
					seen <- observed{r.Method, string(body), r.Header.Clone()}
					fmt.Fprint(w, "ok")
				})
				destination := httptest.NewServer(handler)
				if upgrade {
					destination.Close()
					destination = httptest.NewTLSServer(handler)
				}
				defer destination.Close()
				redirect := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					http.Redirect(w, r, destination.URL+"/final", code)
				})
				source := httptest.NewServer(redirect)
				if !upgrade {
					source.Close()
					source = httptest.NewTLSServer(redirect)
				}
				defer source.Close()
				f, err := New(Options{Insecure: true, Headers: http.Header{
					"Authorization": {"Bearer local"}, "Cookie": {"session=local"}, "X-Trace": {"keep"},
				}})
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				u, _ := url.Parse(source.URL + "/start")
				res, err := f.Send(context.Background(), Request{URL: u, Method: "POST", Body: "local-test-body"})
				if err != nil || res == nil || res.StatusCode != 200 {
					t.Fatalf("response=%+v err=%v", res, err)
				}
				got := <-seen
				method, body := "GET", ""
				if code == 307 || code == 308 {
					method, body = "POST", "local-test-body"
				}
				if got.method != method || got.body != body || got.headers.Get("Authorization") != "" ||
					got.headers.Get("Cookie") != "" || got.headers.Get("X-Trace") != "keep" {
					t.Fatalf("unexpected redirected request: %+v", got)
				}
			})
		}
	}
}
