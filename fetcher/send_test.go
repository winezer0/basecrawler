package fetcher

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// 表驱动：重定向后的方法切换规则（纯函数）。
// 301/302/303 历史上允许改为 GET；307/308 必须保留原方法与 body。
func TestRedirectMethod(t *testing.T) {
	cases := []struct {
		orig     string
		code     int
		wantM    string
		wantKeep bool // 是否保留 body
	}{
		{"POST", 301, "GET", false},
		{"POST", 302, "GET", false},
		{"POST", 303, "GET", false},
		{"POST", 307, "POST", true},
		{"POST", 308, "POST", true},
		{"GET", 301, "GET", true},
		{"DELETE", 302, "GET", false},
		{"PUT", 308, "PUT", true},
	}
	for _, tc := range cases {
		gotM, gotKeep := redirectMethod(tc.orig, tc.code)
		if gotM != tc.wantM || gotKeep != tc.wantKeep {
			t.Errorf("redirectMethod(%s, %d) = (%s, %v), want (%s, %v)",
				tc.orig, tc.code, gotM, gotKeep, tc.wantM, tc.wantKeep)
		}
	}
}

// TestSendMethodAndBody 验证 Send 携带方法与 body 到达服务端。
func TestSendMethodAndBody(t *testing.T) {
	var gotMethod, gotBody, gotHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotMethod, gotBody, gotHeader = r.Method, string(b), r.Header.Get("X-Trace")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	f, err := New(Options{Timeout: 5 * time.Second, MaxBodySize: 1 << 20, Retries: 0})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer f.Close()

	u, _ := url.Parse(srv.URL + "/api/echo")
	resp, err := f.Send(context.Background(), Request{
		Method:  "POST",
		URL:     u,
		Headers: map[string]string{"X-Trace": "t-1", "Content-Type": "application/json"},
		Body:    `{"a":1}`,
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if resp.StatusCode != 200 {
		t.Errorf("status: %d", resp.StatusCode)
	}
	if gotMethod != "POST" || gotBody != `{"a":1}` || gotHeader != "t-1" {
		t.Errorf("服务端收到: method=%q body=%q header=%q", gotMethod, gotBody, gotHeader)
	}
	if !strings.Contains(string(resp.Body), `"ok"`) {
		t.Errorf("body: %s", resp.Body)
	}
}

func TestSendRetainsLast5xxResponseAfterRetries(t *testing.T) {
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "upstream unavailable")
	}))
	defer srv.Close()

	f, err := New(Options{Timeout: 5 * time.Second, MaxBodySize: 1 << 20, Retries: 2})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer f.Close()

	u, _ := url.Parse(srv.URL + "/unavailable")
	resp, err := f.Get(context.Background(), u, "")
	if err == nil {
		t.Fatal("5xx response should still be reported as an error")
	}
	statusErr, ok := err.(*StatusError)
	if !ok || statusErr.Code != http.StatusServiceUnavailable {
		t.Fatalf("unexpected error: %T %v", err, err)
	}
	if attempts != 3 {
		t.Fatalf("request attempts = %d, want 3", attempts)
	}
	if resp == nil {
		t.Fatal("last HTTP response was discarded")
	}
	if resp.StatusCode != http.StatusServiceUnavailable || string(resp.Body) != "upstream unavailable" {
		t.Fatalf("last response = status %d body %q", resp.StatusCode, resp.Body)
	}
	if got := f.Metrics(); got.WireRequests != 3 || got.RetryAttempts != 2 {
		t.Fatalf("fetch metrics = %+v, want 3 wire requests and 2 retries", got)
	}
}

func TestSendDoesNotRetryInternalServerError(t *testing.T) {
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "permanent server error")
	}))
	defer srv.Close()

	f, err := New(Options{Timeout: 5 * time.Second, Retries: 2})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer f.Close()

	u, _ := url.Parse(srv.URL + "/internal-error")
	resp, err := f.Get(context.Background(), u, "")
	statusErr, ok := err.(*StatusError)
	if !ok || statusErr.Code != http.StatusInternalServerError {
		t.Fatalf("unexpected result: response=%+v error=%T %v", resp, err, err)
	}
	if attempts != 1 {
		t.Fatalf("request attempts = %d, want 1", attempts)
	}
	if got := f.Metrics(); got.WireRequests != 1 || got.RetryAttempts != 0 {
		t.Fatalf("fetch metrics = %+v, want one wire request and no retry", got)
	}
}

func TestRetryAfterParsingAndRetryableStatus(t *testing.T) {
	now := time.Date(2026, time.November, 20, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		value string
		want  time.Duration
		ok    bool
	}{
		{name: "seconds", value: "2", want: 2 * time.Second, ok: true},
		{name: "http date", value: now.Add(3 * time.Second).Format(http.TimeFormat), want: 3 * time.Second, ok: true},
		{name: "past date", value: now.Add(-time.Second).Format(http.TimeFormat), want: 0, ok: true},
		{name: "invalid", value: "later", want: 0, ok: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseRetryAfter(tc.value, now)
			if got != tc.want || ok != tc.ok {
				t.Fatalf("parseRetryAfter(%q) = (%s, %v), want (%s, %v)", tc.value, got, ok, tc.want, tc.ok)
			}
		})
	}
	for _, tc := range []struct {
		code int
		want bool
	}{
		{http.StatusTooManyRequests, true},
		{http.StatusBadGateway, true},
		{http.StatusServiceUnavailable, true},
		{http.StatusGatewayTimeout, true},
		{http.StatusInternalServerError, false},
		{http.StatusNotImplemented, false},
	} {
		if got := retryableStatus(tc.code); got != tc.want {
			t.Errorf("retryableStatus(%d) = %v, want %v", tc.code, got, tc.want)
		}
	}
}

// TestSendDefaultsToGET 零值 Method 按 GET 发送。
func TestSendDefaultsToGET(t *testing.T) {
	var gotMethod string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
	}))
	defer srv.Close()

	f, _ := New(Options{Timeout: 5 * time.Second})
	defer f.Close()
	u, _ := url.Parse(srv.URL)
	if _, err := f.Send(context.Background(), Request{URL: u}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if gotMethod != "GET" {
		t.Errorf("默认方法: %q", gotMethod)
	}
}

// TestSendRedirectPreserves307 验证 307 保留方法与 body、301 降级为 GET。
func TestSendRedirectPreserves307(t *testing.T) {
	var methods, bodies []string
	mux := http.NewServeMux()
	mux.HandleFunc("/final", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		methods = append(methods, r.Method)
		bodies = append(bodies, string(b))
		w.WriteHeader(200)
	})
	mux.HandleFunc("/r307", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/final", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/r301", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/final", http.StatusMovedPermanently)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	f, _ := New(Options{Timeout: 5 * time.Second, MaxRedirects: 3})
	defer f.Close()

	u307, _ := url.Parse(srv.URL + "/r307")
	if _, err := f.Send(context.Background(), Request{Method: "POST", URL: u307, Body: "keep-me"}); err != nil {
		t.Fatalf("307 Send: %v", err)
	}
	u301, _ := url.Parse(srv.URL + "/r301")
	if _, err := f.Send(context.Background(), Request{Method: "POST", URL: u301, Body: "drop-me"}); err != nil {
		t.Fatalf("301 Send: %v", err)
	}
	if len(methods) != 2 {
		t.Fatalf("应两次到达 final, got %v", methods)
	}
	if methods[0] != "POST" || bodies[0] != "keep-me" {
		t.Errorf("307 应保留方法与 body: %q %q", methods[0], bodies[0])
	}
	if methods[1] != "GET" || bodies[1] != "" {
		t.Errorf("301 应降级 GET 且丢 body: %q %q", methods[1], bodies[1])
	}
}

// TestSendNilURL 零值防御。
func TestSendNilURL(t *testing.T) {
	f, _ := New(Options{})
	defer f.Close()
	if _, err := f.Send(context.Background(), Request{}); err == nil {
		t.Error("nil URL 应报错")
	}
}

// TestGetStillWorks 确认 Get 委托后行为不变。
func TestGetStillWorks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("Get 应发 GET, got %s", r.Method)
		}
		w.Write([]byte("hi"))
	}))
	defer srv.Close()
	f, _ := New(Options{Timeout: 5 * time.Second})
	defer f.Close()
	u, _ := url.Parse(srv.URL)
	resp, err := f.Get(context.Background(), u, "")
	if err != nil || string(resp.Body) != "hi" {
		t.Fatalf("Get: %v %s", err, resp.Body)
	}
}
