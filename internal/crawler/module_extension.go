package crawler

import (
	"path"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/fetcher"
)

func extensionlessModuleFallback(t task, response *fetcher.Response) *base.Request {
	if response == nil || response.StatusCode != 404 || t.url == nil || t.method != "GET" ||
		t.kind != "chunk" || t.evidence != "module-load" || !strings.HasPrefix(t.source, "js-ast:") {
		return nil
	}
	if t.url.Path == "" || path.Ext(path.Base(t.url.Path)) != "" || strings.HasSuffix(t.url.Path, "/") {
		return nil
	}
	u := *t.url
	u.Path += ".js"
	u.RawPath = ""
	return &base.Request{
		Raw:        u.String(),
		Method:     "GET",
		Source:     t.source,
		Evidence:   t.evidence,
		Confidence: t.confidence,
		Kind:       t.kind,
		Headers:    t.headers,
	}
}
