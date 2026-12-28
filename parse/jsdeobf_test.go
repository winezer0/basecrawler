package parse

import (
	"strconv"
	"strings"
	"testing"

	"github.com/winezer0/basecrawler/internal/jsast"
)

// TestFromJSDeobfEvalString 集成：eval 藏的接口路径经反混淆后被提取。
func TestFromJSDeobfEvalString(t *testing.T) {
	// \x2f = /；混淆内容常规提取拿不到（转义+eval 包裹）
	src := `eval("fetch('\x2fapi\x2fv3\x2fsecret-endpoint')")`
	reqs := FromJS(src, Options{Deobf: DeobfLight})
	if len(reqs) == 0 {
		t.Fatal("反混淆后未提取到结果")
	}
	found := false
	for _, r := range reqs {
		if strings.Contains(r.Raw, "/api/v3/secret-endpoint") {
			found = true
		}
	}
	if !found {
		t.Errorf("结果缺 /api/v3/secret-endpoint：%v", reqs)
	}
}

// TestFromJSDeobfOff 验证关闭 Deobfuscate 时保持旧行为（提取不到）。
func TestFromJSDeobfOff(t *testing.T) {
	src := `eval("fetch('\x2fapi\x2fv3\x2fsecret-endpoint')")`
	reqs := FromJS(src, Options{})
	for _, r := range reqs {
		if strings.Contains(r.Raw, "secret-endpoint") {
			t.Errorf("未开启反混淆不应提取到：%q", r.Raw)
		}
	}
}

// TestFromJSDeobfNormalUnaffected 验证正常代码反混淆不改变提取结果。
func TestFromJSDeobfNormalUnaffected(t *testing.T) {
	src := `fetch('/api/users');fetch('/api/orders/list');`
	base := FromJS(src, Options{})
	with := FromJS(src, Options{Deobf: DeobfLight})
	if len(base) != len(with) {
		t.Errorf("正常代码结果数变化：%d -> %d", len(base), len(with))
	}
}

func TestFromJSExtractsConditionalRequestsFromWebpackEvalWrapper(t *testing.T) {
	module := `fetch("/api/runtime");
function Actions() {
  const site = "framework-nextjs";
  async function load() {
    return fetch("http://127.0.0.1:8090/api/".concat(site, "/catalog"));
  }
  async function search(e) {
    e.preventDefault();
    return fetch("http://127.0.0.1:8090/api/".concat(site, "/search"), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ query: new FormData(e.currentTarget).get("query") })
    });
  }
  return jsxDEV("section", { children: [
    jsxDEV("button", { onClick: load }),
    jsxDEV("form", { onSubmit: search })
  ] });
}`
	source := "eval(__webpack_require__.ts(" + strconv.Quote(module) + "));"
	requests := FromJS(source, Options{
		JSMode: JSModeAST, JSExtract: jsast.AutoWithConditionalCalls, Deobf: DeobfLight,
	})
	want := map[string]string{
		"/api/runtime": "GET",
		"http://127.0.0.1:8090/api/framework-nextjs/catalog": "GET",
		"http://127.0.0.1:8090/api/framework-nextjs/search":  "POST",
	}
	found := make(map[string]Request)
	for _, request := range requests {
		if method, ok := want[request.Raw]; ok {
			if request.Method != method {
				t.Errorf("%s method = %s, want %s", request.Raw, request.Method, method)
			}
			found[request.Raw] = request
		}
	}
	if len(found) != len(want) {
		t.Fatalf("compiled request candidates missing: found=%+v all=%+v", found, requests)
	}
	for _, raw := range []string{
		"http://127.0.0.1:8090/api/framework-nextjs/catalog",
		"http://127.0.0.1:8090/api/framework-nextjs/search",
	} {
		if !found[raw].Conditional || found[raw].Evidence != "request-call" {
			t.Errorf("handler request lost conditional metadata: %+v", found[raw])
		}
	}
	post := found["http://127.0.0.1:8090/api/framework-nextjs/search"]
	if len(post.JSONBodyParams) != 1 || post.JSONBodyParams[0] != "query" || post.Headers["Content-Type"] != "application/json" {
		t.Errorf("POST contract = %+v", post)
	}
}

func TestFromJSDoesNotExecuteComputedWebpackEvalWrapper(t *testing.T) {
	source := `eval(__webpack_require__.ts(loadModuleSource()));`
	requests := FromJS(source, Options{JSMode: JSModeAST, JSExtract: jsast.AutoWithConditionalCalls, Deobf: DeobfLight})
	for _, request := range requests {
		if strings.Contains(request.Raw, "/api/computed") {
			t.Fatalf("computed eval wrapper was treated as static source: %+v", request)
		}
	}
}

func TestEvalSourceMapsDoNotInheritBundleURL(t *testing.T) {
	module := "fetch('/api/observed');\n//# sourceMappingURL=internal.js.map\n"
	source := "eval(" + strconv.Quote(module) + ");\n//# sourceMappingURL=bundle.js.map\n"
	requests := FromJS(source, Options{JSMode: JSModeAST, JSExtract: jsast.AutoWithConditionalCalls, Deobf: DeobfLight})
	found := map[string]bool{}
	for _, request := range requests {
		found[request.Raw] = true
	}
	if found["internal.js.map"] {
		t.Fatalf("eval map inherited bundle context: %+v", requests)
	}
	if !found["bundle.js.map"] || !found["/api/observed"] {
		t.Fatalf("outer map or API lost: %+v", requests)
	}
	inline := "//# sourceMappingURL=data:application/json;base64,e30="
	if got := stripEvalExternalSourceMaps(inline); got != inline {
		t.Fatalf("inline map lost: %q", got)
	}
}

func TestSourceMapGetterKeysAreNotAPICalls(t *testing.T) {
	requests := sourceMapAPILiterals(`headers.get("content-type"); deps.get("length"); form.get("query"); client.get("/api/users");`, "app.js")
	if len(requests) != 1 || requests[0].Raw != "/api/users" {
		t.Fatalf("getter keys or missing API: %+v", requests)
	}
}

func TestEvalMapDirectivesPreserveAddressContext(t *testing.T) {
	for _, reference := range []string{"data:application/json;base64,e30=", "/maps/app.map", "https://assets.example.test/app.map", "//assets.example.test/app.map"} {
		source := "let value=1; /*# sourceMappingURL=" + reference + " */"
		if got := stripEvalExternalSourceMaps(source); got != source {
			t.Errorf("self-contained map removed: %q", reference)
		}
	}
	source := "let text=`\n//# sourceMappingURL=fake.map\n`;\nlet value=1; /*# sourceMappingURL=relative.map */ value++;"
	got := stripEvalExternalSourceMaps(source)
	if !strings.Contains(got, "sourceMappingURL=fake.map") || strings.Contains(got, "sourceMappingURL=relative.map") || !strings.Contains(got, "value++") {
		t.Fatalf("incorrect eval comment transformation: %q", got)
	}
}
