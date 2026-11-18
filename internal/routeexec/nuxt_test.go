package routeexec

import (
	"testing"
	"time"
)

func TestNuxtBootstrapContextSupportsSSRAssetHelpers(t *testing.T) {
	src := []byte(`const config=()=>window?.__NUXT__?.config||window?.useNuxtApp?.().payload?.config; const app=()=>config().app; export const routes=[{path:app().buildAssetsDir+"guide"}];`)
	got, err := ExtractByExec(src, ExecOptions{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range got.Routes {
		if route.Path == "/_nuxt/guide" {
			return
		}
	}
	t.Fatalf("Nuxt asset helper route was not recovered: %+v", got.Routes)
}
