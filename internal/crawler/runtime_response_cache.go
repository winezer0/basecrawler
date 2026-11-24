package crawler

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/winezer0/basecrawler/fetcher"
)

// Explicit public freshness is required before sharing across documents. A
// successful GET alone never makes a credentialed or private response reusable.
func (c *Crawler) publicResponseLifetime(res *fetcher.Response, t task) time.Duration {
	if res.StatusCode != 200 || len(t.headers) != 0 || len(c.opts.Headers) != 0 ||
		res.Header.Get("Set-Cookie") != "" || res.Header.Get("Pragma") != "" {
		return 0
	}
	for _, vary := range strings.Split(res.Header.Get("Vary"), ",") {
		if vary = strings.TrimSpace(vary); vary != "" && !strings.EqualFold(vary, "Accept-Encoding") {
			return 0
		}
	}
	public, seconds := false, int64(0)
	maxAgeSeen, sharedAgeSeen, sharedSeconds := false, false, int64(0)
	for _, directive := range strings.Split(res.Header.Get("Cache-Control"), ",") {
		key, value, _ := strings.Cut(strings.TrimSpace(strings.ToLower(directive)), "=")
		switch key {
		case "no-cache", "no-store", "private":
			return 0
		case "public":
			if value != "" {
				return 0
			}
			public = true
		case "max-age", "s-maxage":
			if key == "max-age" && maxAgeSeen || key == "s-maxage" && sharedAgeSeen {
				return 0
			}
			parsed, err := strconv.ParseInt(strings.Trim(value, `"`), 10, 64)
			if err != nil || parsed <= 0 || parsed > int64((1<<63-1)/int64(time.Second)) {
				return 0
			}
			if key == "max-age" {
				seconds = parsed
				maxAgeSeen = true
			} else {
				sharedSeconds = parsed
				sharedAgeSeen = true
			}
		}
	}
	if !public || seconds <= 0 {
		return 0
	}
	if sharedAgeSeen && sharedSeconds < seconds {
		seconds = sharedSeconds
	}
	lifetime := time.Duration(seconds) * time.Second
	ageDuration := time.Duration(0)
	if age := res.Header.Get("Age"); age != "" {
		seconds, err := strconv.ParseInt(age, 10, 64)
		if err != nil || seconds < 0 || seconds > int64(lifetime/time.Second) {
			return 0
		}
		ageDuration = time.Duration(seconds) * time.Second
	}
	if date := res.Header.Get("Date"); date != "" {
		observed, err := http.ParseTime(date)
		if err != nil {
			return 0
		}
		if apparentAge := time.Since(observed); apparentAge > ageDuration {
			ageDuration = apparentAge
		}
	}
	return lifetime - ageDuration
}

// Caller holds c.mu. Public inputs retain the version of the real response,
// so unrelated downloads cannot repeatedly resume a waiting entry.
func (c *Crawler) runtimeResponseInputRevision(key string) (uint64, bool) {
	if _, exists := c.runtimeResponses[key]; exists {
		return c.runtimeResponseRevision[key], true
	}
	_, input, ok := strings.Cut(key, "\n")
	if !ok {
		return 0, false
	}
	for cached, expires := range c.runtimeResponsePublicUntil {
		if expires.After(time.Now()) && strings.HasSuffix(cached, "\n"+input) {
			return c.runtimeResponseRevision[cached], true
		}
	}
	return 0, false
}
