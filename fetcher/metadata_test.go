package fetcher

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestFetchSiteOriginRelationship(t *testing.T) {
	for _, tc := range []struct{ ref, target, want string }{
		{"https://a.example.test/page", "https://a.example.test:443/api", "same-origin"},
		{"https://a.example.test/page", "https://b.example.test/api", "same-site"},
		{"https://a.example.test/page", "http://a.example.test/api", "cross-site"},
		{"https://a.example.test/page", "https://other.test/api", "cross-site"},
		{"", "https://a.example.test/api", ""},
	} {
		u, _ := url.Parse(tc.target)
		if got := fetchSite(tc.ref, u); got != tc.want {
			t.Errorf("%s -> %s: %s want %s", tc.ref, tc.target, got, tc.want)
		}
	}
}

func TestFetchMetadataRecomputedAfterRedirect(t *testing.T) {
	var site string
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		site = r.Header.Get("Sec-Fetch-Site")
		fmt.Fprint(w, "ok")
	}))
	defer destination.Close()
	var source *httptest.Server
	source = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Sec-Fetch-Site") != "same-origin" {
			t.Errorf("missing initial relation: %v", r.Header)
		}
		http.Redirect(w, r, destination.URL, http.StatusFound)
	}))
	defer source.Close()
	f, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	u, _ := url.Parse(source.URL)
	if _, err = f.Get(context.Background(), u, source.URL+"/page"); err != nil {
		t.Fatal(err)
	}
	if site != "same-site" {
		t.Fatalf("cross-port redirect retained same-origin: %s", site)
	}
}

func TestMetadataRequiredDataEndpointAndExplicitOverride(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Sec-Fetch-Site") != "same-origin" {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"Forbidden"}`)
			return
		}
		fmt.Fprint(w, "null")
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/api/session")
	for _, tc := range []struct {
		ref     string
		headers http.Header
		status  int
	}{
		{"", nil, 400}, {srv.URL + "/docs", nil, 200}, {srv.URL + "/docs", http.Header{"Sec-Fetch-Site": []string{"cross-site"}}, 400},
	} {
		f, err := New(Options{Headers: tc.headers})
		if err != nil {
			t.Fatal(err)
		}
		res, err := f.Get(context.Background(), u, tc.ref)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != tc.status {
			t.Fatalf("ref=%q headers=%v: got %d want %d", tc.ref, tc.headers, res.StatusCode, tc.status)
		}
	}
}
