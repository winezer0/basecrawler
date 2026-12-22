package crawler

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"sort"
	"strings"

	"github.com/winezer0/basecrawler/fetcher"
	"github.com/winezer0/basecrawler/internal/jsext"
)

const maxSourceMapNegativeAliases = 256

type sourceMapNegativeEntry struct {
	key      string
	sequence uint64
}

func isSourceMapFetch(t task) bool {
	if requestMethod(t.method) != "GET" {
		return false
	}
	return t.source == "sourcemap" || t.source == "sourcemap:section" ||
		t.attribute == "sourceMappingURL" || t.evidence == jsext.EvidenceComment
}

func sourceMapCacheURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	u.Fragment = ""
	u.RawFragment = ""
	return u.String()
}

func sourceMapCacheKey(raw string, headers map[string]string) string {
	canonicalURL := sourceMapCacheURL(raw)
	if canonicalURL == "" {
		return ""
	}
	canonicalHeaders := make(map[string]string, len(headers))
	for key, value := range headers {
		canonicalHeaders[strings.ToLower(strings.TrimSpace(key))] = strings.TrimSpace(value)
	}
	keys := make([]string, 0, len(canonicalHeaders))
	for key := range canonicalHeaders {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var context strings.Builder
	for _, key := range keys {
		context.WriteString(key)
		context.WriteByte(':')
		context.WriteString(canonicalHeaders[key])
		context.WriteByte('\n')
	}
	digest := sha256.Sum256([]byte(context.String()))
	return canonicalURL + "\x00" + hex.EncodeToString(digest[:])
}

func (c *Crawler) sourceMapNegativeHit(t task, raw string) bool {
	if t.url == nil || requestMethod(t.method) != "GET" {
		return false
	}
	key := sourceMapCacheKey(raw, t.headers)
	if key == "" {
		return false
	}
	c.mu.Lock()
	_, found := c.sourceMapNegatives[key]
	c.mu.Unlock()
	return found
}

func (c *Crawler) rememberSourceMapNegative(t task, res *fetcher.Response) {
	if !isSourceMapFetch(t) || res == nil || res.StatusCode != 404 && res.StatusCode != 410 {
		return
	}
	aliases := []string{t.url.String()}
	aliases = append(aliases, res.Redirects...)
	if res.URL != nil {
		aliases = append(aliases, res.URL.String())
	}
	c.storeSourceMapNegativeAliases(aliases, t.headers)
}

// rememberSourceMapRedirectAlias records an alias only after a prior request
// established that its observed redirect target returned 404 or 410.
func (c *Crawler) rememberSourceMapRedirectAlias(t task, res *fetcher.Response) {
	if !isSourceMapFetch(t) || res == nil || res.StatusCode < 300 || res.StatusCode >= 400 || len(res.Redirects) == 0 {
		return
	}
	knownMiss := false
	for _, alias := range res.Redirects {
		if c.sourceMapNegativeHit(t, alias) {
			knownMiss = true
			break
		}
	}
	if knownMiss {
		aliases := append([]string{t.url.String()}, res.Redirects...)
		c.storeSourceMapNegativeAliases(aliases, t.headers)
	}
}

func (c *Crawler) storeSourceMapNegativeAliases(aliases []string, headers map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sourceMapNegatives == nil {
		c.sourceMapNegatives = make(map[string]uint64)
	}
	for _, alias := range aliases {
		key := sourceMapCacheKey(alias, headers)
		if key == "" {
			continue
		}
		if _, exists := c.sourceMapNegatives[key]; exists {
			continue
		}
		c.sourceMapNegativeSequence++
		sequence := c.sourceMapNegativeSequence
		c.sourceMapNegatives[key] = sequence
		c.sourceMapNegativeOrder = append(c.sourceMapNegativeOrder, sourceMapNegativeEntry{key: key, sequence: sequence})
		for len(c.sourceMapNegatives) > maxSourceMapNegativeAliases {
			oldest := c.sourceMapNegativeOrder[0]
			c.sourceMapNegativeOrder = c.sourceMapNegativeOrder[1:]
			if c.sourceMapNegatives[oldest.key] == oldest.sequence {
				delete(c.sourceMapNegatives, oldest.key)
			}
		}
	}
}
