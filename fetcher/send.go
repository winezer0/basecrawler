package fetcher

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

// Request 描述一次要发送的请求。Method 空按 GET；Body 为字符串
// （测试请求的 body 都是 KB 级，不值得为它引 io.Reader）。
type Request struct {
	Method  string
	URL     *url.URL
	Referer string
	Headers map[string]string
	Body    string
	// SkipRedirect reports whether a known alias should not be fetched. The
	// redirect response and Location remain in the returned response evidence.
	SkipRedirect func(target *url.URL) bool
}

// redirectMethod 返回重定向后应使用的方法与是否保留 body。
// 301/302/303 历史上允许（且普遍）降级为 GET；307/308 必须保留。
// 纯函数。
func redirectMethod(orig string, code int) (string, bool) {
	switch code {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther:
		if orig != http.MethodGet && orig != http.MethodHead {
			return http.MethodGet, false
		}
		return orig, true
	case http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return orig, true
	}
	return orig, true
}

// Send 发送任意方法与 body 的请求，复用 Get 的全部机制：
// 按 host 限并发、全局限速、5xx 重试、重定向链记录、body 截断。
func (f *Fetcher) Send(ctx context.Context, req Request) (*Response, error) {
	if req.URL == nil {
		return nil, errors.New("nil url")
	}
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}

	release, err := f.acquireHost(ctx, req.URL.Host)
	if err != nil {
		return nil, err
	}
	defer release()

	if f.limiter != nil {
		if err := f.limiter.wait(ctx); err != nil {
			return nil, err
		}
	}

	attempts := f.opts.Retries + 1
	var lastErr error
	var lastResponse *Response
	for i := 0; i < attempts; i++ {
		if i > 0 {
			f.retryAttempts.Add(1)
		}
		res, err := f.doWithRedirects(ctx, method, req)
		if err == nil {
			return res, nil
		}
		lastResponse = res
		lastErr = err
		var se *StatusError
		if errors.As(err, &se) && !retryableStatus(se.Code) {
			return res, err
		}
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		backoff := retryDelay(res, i, time.Now())
		timer := time.NewTimer(backoff)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return res, ctx.Err()
		}
	}
	// A final 5xx still carries useful status, headers, and body evidence. Keep
	// that response alongside the error so callers can report the failed URL.
	return lastResponse, lastErr
}

func retryableStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

const maxRetryAfter = 30 * time.Second

func retryDelay(res *Response, retryIndex int, now time.Time) time.Duration {
	if res != nil && res.Header != nil {
		if delay, ok := parseRetryAfter(res.Header.Get("Retry-After"), now); ok {
			if delay > maxRetryAfter {
				return maxRetryAfter
			}
			return delay
		}
	}
	delay := 100 * time.Millisecond
	for i := 0; i < retryIndex && delay < time.Second; i++ {
		delay *= 2
	}
	if delay > time.Second {
		return time.Second
	}
	return delay
}

func parseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil {
		if seconds < 0 {
			return 0, false
		}
		if seconds > int64(maxRetryAfter/time.Second) {
			return maxRetryAfter, true
		}
		return time.Duration(seconds) * time.Second, true
	}
	when, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}
	delay := when.Sub(now)
	if delay < 0 {
		delay = 0
	}
	if delay > maxRetryAfter {
		delay = maxRetryAfter
	}
	return delay, true
}

// Get 保留的 GET 便捷入口，行为委托 Send。
func (f *Fetcher) Get(ctx context.Context, u *url.URL, referer string) (*Response, error) {
	return f.Send(ctx, Request{Method: http.MethodGet, URL: u, Referer: referer})
}

// doWithRedirects 手动跟随重定向，收集整条跳转链。
// method/body 按 redirectMethod 规则在跳转间演进。
func (f *Fetcher) doWithRedirects(ctx context.Context, method string, req Request) (*Response, error) {
	cur := req.URL
	var chain []string
	var lastStatus int
	var lastHeader http.Header
	body := req.Body
	// Merge once: a later hop must not restore credentials removed by an earlier
	// origin change. Normalize names without mutating either caller-owned map.
	headers := make(http.Header, len(f.opts.Headers)+len(req.Headers))
	for name, values := range f.opts.Headers {
		headers.Del(name)
		for _, value := range values {
			headers.Add(name, value)
		}
	}
	for name, value := range req.Headers {
		headers.Set(name, value)
	}

	for hop := 0; hop <= f.opts.MaxRedirects; hop++ {
		// typed-nil 陷阱：*bytes.Reader(nil) 传给 io.Reader 后接口非空，
		// NewRequestWithContext 会对其调 Len() 而 panic。空 body 传真正的 nil。
		var bodyReader io.Reader
		if body != "" {
			bodyReader = bytes.NewReader([]byte(body))
		}
		httpReq, err := http.NewRequestWithContext(ctx, method, cur.String(), bodyReader)
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("User-Agent", f.opts.UserAgent)
		httpReq.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
		httpReq.Header.Set("Accept-Language", "en-US,en;q=0.9,zh-CN;q=0.8")
		httpReq.Header.Set("Accept-Encoding", "gzip, deflate")
		if req.Referer != "" {
			httpReq.Header.Set("Referer", req.Referer)
			if site := fetchSite(req.Referer, cur); site != "" {
				httpReq.Header.Set("Sec-Fetch-Site", site)
			}
		}
		for k, vs := range headers {
			httpReq.Header.Del(k)
			for _, v := range vs {
				httpReq.Header.Add(k, v)
			}
		}

		f.wireRequests.Add(1)
		resp, err := f.client.Do(httpReq)
		headerReceivedAt := time.Now()
		if err != nil {
			return nil, err
		}

		lastStatus = resp.StatusCode
		lastHeader = resp.Header

		if isRedirect(resp.StatusCode) {
			loc := resp.Header.Get("Location")
			if loc != "" {
				if next, err := cur.Parse(loc); err == nil && next.Host != "" {
					chain = append(chain, next.String())
					drainClose(resp.Body)
					// NoRedirects：重定向目标本身记录为资产，但不追进去抓。
					if f.opts.NoRedirects {
						break
					}
					if f.opts.RedirectAllowed != nil && !f.opts.RedirectAllowed(cur, next) {
						break
					}
					if req.SkipRedirect != nil && req.SkipRedirect(next) {
						break
					}
					nextMethod, keepBody := redirectMethod(method, resp.StatusCode)
					method = nextMethod
					if !keepBody {
						body = ""
					}
					if !sameHTTPOrigin(cur, next) {
						for _, name := range []string{"Authorization", "Cookie", "Cookie2", "Proxy-Authorization"} {
							headers.Del(name)
						}
					}
					cur = next
					continue
				}
			}
			drainClose(resp.Body)
			break
		}

		b, truncated, err := readBodyLimited(resp, f.opts.MaxBodySize)
		out := &Response{
			HeaderReceivedAt: headerReceivedAt,
			Truncated:        truncated,
			URL:              cur,
			StatusCode:       resp.StatusCode,
			Header:           lastHeader,
			ContentType:      resp.Header.Get("Content-Type"),
			Body:             b,
			Redirects:        chain,
		}
		if err != nil {
			return out, err
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			return out, &StatusError{Code: resp.StatusCode}
		}
		return out, nil
	}
	return &Response{
		URL:         cur,
		StatusCode:  lastStatus,
		Header:      lastHeader,
		ContentType: lastHeader.Get("Content-Type"),
		Redirects:   chain,
	}, nil
}

func sameHTTPOrigin(a, b *url.URL) bool {
	return a != nil && b != nil && strings.EqualFold(a.Scheme, b.Scheme) &&
		strings.EqualFold(a.Hostname(), b.Hostname()) && effectiveHTTPPort(a) == effectiveHTTPPort(b)
}

func effectiveHTTPPort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

// fetchSite derives the relationship for every redirect hop from the observed
// referring URL. It does not invent browser state or label cross-origin as same-origin.
func fetchSite(referer string, target *url.URL) string {
	ref, err := url.Parse(referer)
	if err != nil || ref.Host == "" || target == nil || (ref.Scheme != "http" && ref.Scheme != "https") {
		return ""
	}
	if sameHTTPOrigin(ref, target) {
		return "same-origin"
	}
	if strings.EqualFold(ref.Scheme, target.Scheme) {
		if strings.EqualFold(ref.Hostname(), target.Hostname()) {
			return "same-site"
		}
		a, e1 := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(ref.Hostname()))
		b, e2 := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(target.Hostname()))
		if e1 == nil && e2 == nil && a == b {
			return "same-site"
		}
	}
	return "cross-site"
}
