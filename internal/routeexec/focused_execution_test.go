package routeexec

import (
	"strings"
	"testing"
)

func TestVendorSyntaxDoesNotJustifyExecution(t *testing.T) {
	for _, src := range []string{`export const x = new Worker("./worker.js");`, `const __vite__mapDeps=[]; import("./chunk.js");`} {
		if LooksExecutable([]byte(strings.Repeat("/*padding*/", 20) + src)) {
			t.Fatal("generic ESM/vendor executed")
		}
	}
}

func TestVirtualTimersCollectRoutesAndCancel(t *testing.T) {
	src := []byte(`export const routes=[]; var gone=setTimeout(function(){routes.push({path:"/canceled"})},0); clearTimeout(gone); setTimeout(function(value){routes.push({path:"/"+value})},0,"delayed");`)
	res, err := ExtractByExec(src, ExecOptions{})
	if err != nil || len(res.Routes) != 1 || res.Routes[0].Path != "/delayed" {
		t.Fatalf("%+v %v", res, err)
	}
	_, err = ExtractByExec([]byte(`export const routes=[]; setInterval(function(){routes.push({path:"/forever"})},0);`), ExecOptions{})
	if err == nil || !strings.Contains(err.Error(), "timer callback limit") {
		t.Fatalf("unbounded interval: %v", err)
	}
}

func TestObservedDependencyExportsUsed(t *testing.T) {
	src := []byte(`import {names} from "./data.js"; export const routes=names.map(function(n){return {path:"/"+n}});`)
	res, err := ExtractByExec(src, ExecOptions{SourceURL: "https://example.test/app.js", Modules: map[string][]byte{"https://example.test/data.js": []byte(`export const names=["one","two"];`)}})
	if err != nil || len(res.Routes) != 2 {
		t.Fatalf("%+v %v", res, err)
	}
}
