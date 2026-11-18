package crawler

import (
	"github.com/winezer0/basecrawler/base"
	"strings"
)

func resourceRequest(r base.Request) bool {
	if r.Method != "" && r.Method != "GET" || r.Confidence != "" && r.Confidence != "certain" {
		return false
	}
	// Bundler dependency tables can expose concrete module files without a
	// syntactic import call. Keep them in the resource lane, unlike bare event
	// names or symbol strings. Templates remain excluded by the guard above.
	path := strings.ToLower(strings.Split(strings.Split(r.Raw, "?")[0], "#")[0])
	if strings.HasPrefix(r.Source, "js-ast:") && (strings.HasSuffix(path, ".js") || strings.HasSuffix(path, ".mjs") || strings.HasSuffix(path, ".cjs")) {
		return true
	}
	return r.Kind == "resource" || r.Kind == "chunk" || r.Source == "script" && r.Attribute == "src" || r.Source == "sourcemap" || strings.HasPrefix(r.Source, "chunk:") || r.Source == "svelte:manifest-script" || r.Source == "css" && strings.HasSuffix(strings.ToLower(strings.Split(r.Raw, "?")[0]), ".css")
}
func resourceTask(t task) bool {
	return resourceRequest(base.Request{Raw: t.url.String(), Method: t.method, Kind: t.kind, Source: t.source, Attribute: t.attribute})
}
