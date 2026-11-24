package parse

import "testing"

func TestStringLoaderConfigurationIsNotARoute(t *testing.T) {
	for _, tc := range []struct {
		src   string
		route bool
	}{
		{`const config={path:"/assets/image",loader:"default"}`, false},
		{`const routes=[{path:"/assets/image",loader:loadImage}]`, true},
		{`const routes=[{path:"/assets/image",component:View,loader:"custom"}]`, true},
		{`const routes=[{path:"/assets/image",method:"GET"}]`, true},
	} {
		_, got := routePaths(t, tc.src)["/assets/image"]
		if got != tc.route {
			t.Errorf("route=%v want=%v: %s", got, tc.route, tc.src)
		}
	}
}
