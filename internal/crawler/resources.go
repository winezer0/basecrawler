package crawler

import (
	"github.com/winezer0/basecrawler/base"
	"strings"
)

func resourceRequest(r base.Request) bool {
	if r.Method != "" && r.Method != "GET" || r.Confidence != "" && r.Confidence != "certain" {
		return false
	}
	return r.Kind == "resource" || r.Kind == "chunk" || r.Source == "script" && r.Attribute == "src" || r.Source == "sourcemap" || strings.HasPrefix(r.Source, "chunk:") || r.Source == "svelte:manifest-script" || r.Source == "css" && strings.HasSuffix(strings.ToLower(strings.Split(r.Raw, "?")[0]), ".css")
}
func resourceTask(t task) bool {
	return resourceRequest(base.Request{Raw: t.url.String(), Method: t.method, Kind: t.kind, Source: t.source, Attribute: t.attribute})
}
