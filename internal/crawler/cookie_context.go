package crawler

import (
	"net/http"
	"strings"

	"github.com/winezer0/basecrawler/fetcher"
	"github.com/winezer0/basecrawler/internal/routeexec"
)

// observedDocumentCookies does not create a network jar. An authored Cookie
// header has no HttpOnly/domain metadata and therefore is not exposed to JS.
func (c *Crawler) observedDocumentCookies(res *fetcher.Response, t task) *routeexec.DocumentCookieContext {
	context := &routeexec.DocumentCookieContext{}
	if res == nil || res.Truncated || len(res.Redirects) > 0 {
		return context
	}
	for k, v := range c.opts.Headers {
		if strings.EqualFold(k, "Cookie") && len(v) > 0 {
			return context
		}
	}
	for k := range t.headers {
		if strings.EqualFold(k, "Cookie") {
			return context
		}
	}
	values := res.Header.Values("Set-Cookie")
	if len(values) > 128 {
		return context
	}
	size := 0
	for _, v := range values {
		size += len(v)
		if len(v) > 4096 || size > 64<<10 {
			return &routeexec.DocumentCookieContext{}
		}
		cookie, err := http.ParseSetCookie(v)
		if err != nil {
			return &routeexec.DocumentCookieContext{}
		}
		context.Cookies = append(context.Cookies, cookie)
	}
	context.Known = true
	context.ObservedAt = res.HeaderReceivedAt
	return context
}
