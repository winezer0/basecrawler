package routeexec

import (
	"strings"
	"testing"
)

func TestLooksExecutable(t *testing.T) {
	if LooksExecutable([]byte("createRouter({routes:[]})")) {
		t.Fatal("short scripts must not enter the execution path")
	}
	if LooksExecutable([]byte(strings.Repeat("x", 200))) {
		t.Fatal("ordinary scripts must not enter the execution path")
	}
	bundleOnly := []byte(`/* ` + strings.Repeat("p", 160) + ` */ var __NUXT__ = 1;`)
	if LooksExecutable(bundleOnly) {
		t.Fatal("a bundle marker without execution markers must be rejected")
	}
	withExec := []byte(`/* ` + strings.Repeat("p", 160) + ` */ createRouter({routes:[]});`)
	if !LooksExecutable(withExec) {
		t.Fatal("bundle and execution markers should pass the guard")
	}
}
