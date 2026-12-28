package routeexec

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestExecESMModule：Vite 风格 ESM chunk——goja 脚本模式解析必挂，
// 走 esbuild 转译路径后应能恢复运行时生成（map）的路由与动态 import。
// 这是此前「ESM/Vite 结构性失效」的回归测试。
func TestExecESMModule(t *testing.T) {
	src := strings.Join([]string{
		`import { ref } from "vue";`,
		`const sections = ["billing", "audit", "settings"];`,
		`export const routes = sections.map(s => ({ path: "/" + s, name: s }));`,
		`export default [`,
		`  { path: "/admin/users/:id", name: "user", component: () => import("./user.js") },`,
		`  { path: "/report", name: "report", component: () => import("./report.js") },`,
		`];`,
	}, "\n")

	res, err := ExtractByExec([]byte(src), ExecOptions{Timeout: 3 * time.Second})
	if err != nil {
		t.Fatalf("ESM 执行失败: %v", err)
	}
	paths := map[string]bool{}
	for _, r := range res.Routes {
		paths[r.Path] = true
	}
	// 静态拿不到的 map 生成路由必须出现
	for _, want := range []string{"/billing", "/audit", "/settings", "/admin/users/:id", "/report"} {
		if !paths[want] {
			t.Errorf("缺路由 %s，得到 %v", want, paths)
		}
	}
	if len(res.Chunks) == 0 {
		t.Errorf("动态 import 的模块 id 未捕获")
	}
}

// TestExecESMCreateRouter：Vue Router 初始化走 stub 捕获的场景。
func TestExecESMImportMetaURLUsesModuleSource(t *testing.T) {
	rootURL := "https://example.test/app/entry.js"
	moduleURL := "https://example.test/app/routes.js"
	src := `import { route } from "./routes.js";
export const routes = [
  { path: import.meta.url.replace(/^https:\/\/[^/]+/, "") },
  route
];`
	modules := map[string][]byte{
		moduleURL: []byte(`export const route = { path: import.meta.url.replace(/^https:\/\/[^/]+/, "") };`),
	}

	res, err := ExtractByExec([]byte(src), ExecOptions{
		SourceURL: rootURL,
		Modules:   modules,
		Timeout:   3 * time.Second,
	})
	if err != nil {
		t.Fatalf("ESM import.meta.url execution failed: %v", err)
	}
	paths := map[string]bool{}
	for _, route := range res.Routes {
		paths[route.Path] = true
	}
	for _, want := range []string{"/app/entry.js", "/app/routes.js"} {
		if !paths[want] {
			t.Errorf("missing URL-derived route %q; got %v", want, paths)
		}
	}
}

func TestExecESMCreateRouter(t *testing.T) {
	src := strings.Join([]string{
		`import { createRouter, createWebHistory } from "vue-router";`,
		`export const router = createRouter({`,
		`  history: createWebHistory(),`,
		`  routes: [{ path: "/dashboard", name: "dash" }],`,
		`});`,
	}, "\n")

	res, err := ExtractByExec([]byte(src), ExecOptions{Timeout: 3 * time.Second})
	if err != nil {
		t.Fatalf("ESM 执行失败: %v", err)
	}
	found := false
	for _, r := range res.Routes {
		if r.Path == "/dashboard" {
			found = true
		}
	}
	if !found {
		t.Errorf("createRouter 路由未捕获，得到 %v", res.Routes)
	}
}

func TestESMModuleCanDeclareCommonJSExportsName(t *testing.T) {
	source := `const exports = { path: "/local-binding" }; export const routes = [{ path: exports.path }];`
	got, err := ExtractByExec([]byte(source), ExecOptions{SourceURL: "https://example.test/entry.js", Timeout: 3 * time.Second})
	if err != nil {
		t.Fatalf("ESM module with a local exports binding failed: %v", err)
	}
	if len(got.Routes) != 1 || got.Routes[0].Path != "/local-binding" {
		t.Fatalf("routes = %+v, want local binding route", got.Routes)
	}
}

func TestNestedESMModuleCanDeclareCommonJSExportsName(t *testing.T) {
	got, err := ExtractByExec([]byte(`import { route } from "./routes.js"; export const routes = [route];`), ExecOptions{
		SourceURL: "https://example.test/entry.js",
		Modules: map[string][]byte{
			"https://example.test/routes.js": []byte(`const exports = { path: "/nested-local-binding" }; export const route = { path: exports.path };`),
		},
		Timeout: 3 * time.Second,
	})
	if err != nil {
		t.Fatalf("nested ESM module with a local exports binding failed: %v", err)
	}
	if len(got.Routes) != 1 || got.Routes[0].Path != "/nested-local-binding" {
		t.Fatalf("routes = %+v, want nested local binding route", got.Routes)
	}
}

func TestModuleDependencyLimitStopsBeforeUnexecutedExports(t *testing.T) {
	modules := map[string][]byte{}
	var imports []string
	for i := 0; i < 17; i++ {
		path := fmt.Sprintf("https://example.test/m%d.js", i)
		imports = append(imports, fmt.Sprintf(`import "%s";`, path))
		modules[path] = []byte(`export const dependency=true;`)
	}
	src := strings.Join(imports, "\n") + "\nexport const routes=[{path:\"/kept-static-result\"}];"
	limited := false
	got, err := ExtractByExec([]byte(src), ExecOptions{SourceURL: "https://example.test/entry.js", Modules: modules, OnLimit: func(reason string) {
		if reason == "module_dependency_limit" {
			limited = true
		}
	}})
	if !errors.Is(err, ErrModuleDependencyLimit) || !limited || len(got.Routes) != 0 {
		t.Fatalf("routes=%+v limited=%v err=%v", got, limited, err)
	}
}

// TestRewriteDynamicImport：代码区的 import( 被改写，字符串里的不被碰。
func TestRewriteDynamicImport(t *testing.T) {
	src := []byte(`var s = "call import( 'x' ) here"; export {a}; load(import("./y.js"));`)
	out := rewriteDynamicImport(src)
	if !strings.Contains(string(out), `import( 'x' )`) {
		t.Errorf("字符串字面量被误改:\n%s", out)
	}
	if !strings.Contains(string(out), `__import("./y.js")`) {
		t.Errorf("动态 import 未被改写:\n%s", out)
	}
	// import.meta 不在改写范围（esbuild 已处理）；裸 import 后无 ( 不动
	if strings.Contains(string(out), `__import {`) {
		t.Errorf("静态 import 被误改:\n%s", out)
	}
}

func TestESMDependencyBudgetsHonorConfiguredCountAndBytes(t *testing.T) {
	body := []byte(`export const value=1;`)
	modules := map[string][]byte{"https://example.test/a.js": body, "https://example.test/b.js": body}
	for _, tc := range []struct {
		name         string
		count, bytes int
		limited      bool
	}{
		{"default", 0, 0, false}, {"count", 1, 0, true}, {"count exact", 2, 0, false}, {"bytes", 2, len(body), true}, {"bytes exact", 2, 2 * len(body), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExtractByExec([]byte(`import './a.js';import './b.js';export const routes=[{path:'/ready'}];`), ExecOptions{SourceURL: "https://example.test/main.js", Modules: modules, MaxDependencyModules: tc.count, MaxDependencyBytes: tc.bytes})
			if tc.limited {
				if !errors.Is(err, ErrModuleDependencyLimit) {
					t.Fatalf("budget not enforced: %+v %v", got, err)
				}
			} else if err != nil || len(got.Routes) != 1 || got.Routes[0].Path != "/ready" {
				t.Fatalf("allowed input blocked: %+v %v", got, err)
			}
		})
	}
}

func TestDependencyStopPreservesObservedPOSTContract(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];fetch('/api/submit?mode=preview',{method:'POST',headers:{'Content-Type':'application/json','X-Context':'observed'},body:JSON.stringify({query:'blue'})});require('./missing.js');fetch('/api/invented',{method:'POST',body:'unknown'});`), ExecOptions{SourceURL: "https://example.test/app.js", DocumentURL: "https://example.test/page"})
	if !errors.Is(err, ErrDependencyPending) || len(got.Requests) != 1 {
		t.Fatalf("requests=%+v error=%v", got, err)
	}
	request := got.Requests[0]
	headers := map[string]string{}
	for key, value := range request.Headers {
		headers[strings.ToLower(key)] = value
	}
	if request.Method != "POST" || request.Raw != "https://example.test/api/submit?mode=preview" || request.RequestBody == nil || *request.RequestBody != `{"query":"blue"}` || headers["content-type"] != "application/json" || headers["x-context"] != "observed" {
		t.Fatalf("observed contract changed: %+v", request)
	}
}
