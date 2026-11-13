package routeexec

import (
	"bytes"

	"github.com/winezer0/basecrawler/parse"
)

var executableMarkers = [][]byte{
	[]byte("webpackChunk"), []byte("webpackJsonp"), []byte("__webpack_require__"),
	[]byte("createRouter"), []byte("createWebHistory"), []byte("createBrowserRouter"),
	[]byte("vue-router"), []byte("RouterModule"), []byte("forRoot"),
	[]byte("routes:"), []byte("routes="), []byte("children:"),
	[]byte("__vite__mapDeps"), []byte("import("), []byte("export "),
}

// LooksExecutable reports whether a bundle has markers that justify sandbox execution.
func LooksExecutable(src []byte) bool {
	if len(src) < 128 || !parse.LooksLikeBundle(src) {
		return false
	}
	for _, marker := range executableMarkers {
		if bytes.Contains(src, marker) {
			return true
		}
	}
	return false
}
