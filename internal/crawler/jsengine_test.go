package crawler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/winezer0/basecrawler/internal/jsast"
	"github.com/winezer0/basecrawler/internal/jsext"
)

func TestFetcherCallbackURLIsRequestedWithoutSendingBareLiteral(t *testing.T) {
	var apiCalls, unusedCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<script src="/app.js"></script>`)
		case "/app.js":
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprint(w, `var endpoint="/api/show-consent-banner",unused="/api/not-requested";function showBanner(){let {showBannerApiUrl:a=endpoint}=getConfig();return useSWR(a,a=>(function(a=endpoint){return fetch(a).then(r=>r.json())})(a))}`)
		case "/api/show-consent-banner":
			apiCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{ "showBanner": false }`)
		case "/api/not-requested":
			unusedCalls.Add(1)
			fmt.Fprint(w, `{}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	opts := testNoProbeOptions()
	opts.Concurrency, opts.MaxDepth, opts.MaxURLs = 1, 2, 10
	opts.RouteExec = false
	opts.FollowRobots, opts.FollowSitemap, opts.FollowLLMS = false, false, false
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	results, err := c.Crawl(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if got := apiCalls.Load(); got != 1 {
		t.Fatalf("request-backed endpoint dispatched %d times, want 1", got)
	}
	if got := unusedCalls.Load(); got != 0 {
		t.Fatalf("bare URL literal dispatched %d times, want 0", got)
	}
	foundResponse, foundClue := false, false
	for _, result := range results {
		if strings.HasSuffix(result.URL, "/api/show-consent-banner") && result.StatusCode == http.StatusOK && result.Evidence == jsext.EvidenceCall {
			foundResponse = true
		}
		if strings.HasSuffix(result.URL, "/api/not-requested") && result.StatusCode == 0 && result.Confidence == "clue" {
			foundClue = true
		}
	}
	if !foundResponse || !foundClue {
		t.Fatalf("request/clue results missing: response=%t clue=%t results=%+v", foundResponse, foundClue, results)
	}
}

// TestDefaultJSEngineIsAuto 锁住默认引擎：零值配置也必须拿到 AST 能力。
//
// 之前默认是 regex，导致 AST 的全部收益（拼接还原、方法、参数、去噪）
// 在默认使用下都拿不到——探针只有 11/19，而切到 AST 是 13/19。
func TestDefaultJSEngineIsAuto(t *testing.T) {
	if got := testNoProbeOptions().JSEngine; got != JSEngineAuto {
		t.Fatalf("默认引擎 = %q，期望 %q", got, JSEngineAuto)
	}
	if len(engineChain("")) == 0 {
		t.Fatal("零值引擎名必须落到默认链上，否则库使用者会静默退化成 regex")
	}
}

// TestAutoEngineHandlesESM exercises static module lowering through auto.
func TestAutoEngineHandlesESM(t *testing.T) {
	const src = `import{a}from"./chunks/runtime.js";
export{a}from"./chunks/shared.js";
const API=import.meta.env.VITE_API;
fetch(API+"/v1/users");
export{API};`

	if _, err := engineChain(JSEngineGoja)[0].Parse([]byte(src)); err != nil {
		t.Fatal("Goja must accept lowered ESM")
	}

	fn := adaptEngine(engineChain(JSEngineAuto))
	if fn == nil {
		t.Fatal("auto 链不应为空")
	}
	reqs, ok := fn(src)
	if !ok {
		t.Fatal("auto must accept lowered ESM")
	}

	var urls []string
	for _, r := range reqs {
		urls = append(urls, r.Raw)
	}
	joined := strings.Join(urls, " ")
	for _, want := range []string{"runtime.js", "shared.js", "/v1/users"} {
		if !strings.Contains(joined, want) {
			t.Errorf("缺少 %q，实际: %v", want, urls)
		}
	}
	for _, req := range reqs {
		if strings.Contains(req.Raw, "/v1/users") && req.Source != "js-ast:goja" {
			t.Fatalf("ESM request source = %q, want js-ast:goja", req.Source)
		}
	}
}

// TestVarLiteralNeedsEndpointShape 说明裸变量赋值的取舍：
// 深层路径算端点，浅层前缀不算。
func TestAutoEngineMergesUninvokedRequestCallsWithRuntimeFindings(t *testing.T) {
	src := `const runtime = fetch("/api/runtime");
function Actions() {
  const site = "framework-nextjs";
  async function load() {
    return fetch("http://127.0.0.1:8090/api/".concat(site, "/catalog"));
  }
  async function search(e) {
    return fetch("http://127.0.0.1:8090/api/".concat(site, "/search"), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ query: new FormData(e.currentTarget).get("query") })
    });
  }
  return <section>
    <button onClick={load}>Load catalog</button>
    <form onSubmit={search}><button>Search</button></form>
    <output>{runtime}</output>
  </section>;
}`
	reqs, ok := adaptEngine(engineChain(JSEngineAuto))(src)
	if !ok {
		t.Fatal("auto engine did not parse mixed module and handler source")
	}
	want := map[string]string{
		"http://127.0.0.1:8090/api/framework-nextjs/catalog": "GET",
		"http://127.0.0.1:8090/api/framework-nextjs/search":  "POST",
	}
	foundRuntime, foundCatalog, foundSearch := false, false, false
	for _, request := range reqs {
		if request.Raw == "/api/runtime" && request.Method == "GET" {
			foundRuntime = true
		}
		if method, exists := want[request.Raw]; exists {
			if !request.Conditional || request.Evidence != "request-call" {
				t.Errorf("uninvoked handler evidence lost its conditional request-call metadata: %+v", request)
			}
			if request.Method != method {
				t.Errorf("%s method = %q, want %q", request.Raw, request.Method, method)
			}
			if method == "POST" {
				if len(request.JSONBodyParams) != 1 || request.JSONBodyParams[0] != "query" || request.Headers["Content-Type"] != "application/json" {
					t.Errorf("POST request contract = %+v", request)
				}
				foundSearch = true
			} else {
				foundCatalog = true
			}
		}
	}
	if !foundRuntime || !foundCatalog || !foundSearch {
		t.Fatalf("merged evidence incomplete: runtime=%t catalog=%t search=%t requests=%+v", foundRuntime, foundCatalog, foundSearch, reqs)
	}
}

func TestVarLiteralNeedsEndpointShape(t *testing.T) {
	cases := []struct {
		src  string
		want string
		bad  string
	}{
		{"var ep=\"/api/hidden/endpoint\";", "/api/hidden/endpoint", ""},
		{"var f=\"/static/js/app.js\";", "/static/js/app.js", ""},
		{"var base=\"/api/v3\";", "", "/api/v3"},
		{"var base=\"/api/v3\";fetch(base+\"/users\");", "", "/api/v3"},
	}
	fn := adaptEngine(engineChain(JSEngineAuto))
	for _, c := range cases {
		reqs, ok := fn(c.src)
		if !ok {
			t.Errorf("%q 解析失败", c.src)
			continue
		}
		var urls []string
		for _, r := range reqs {
			urls = append(urls, r.Raw)
		}
		joined := " " + strings.Join(urls, " ") + " "
		if c.want != "" && !strings.Contains(joined, " "+c.want+" ") {
			t.Errorf("%q 应拿到 %q，实际 %v", c.src, c.want, urls)
		}
		if c.bad != "" && strings.Contains(joined, " "+c.bad+" ") {
			t.Errorf("%q 不应把 %q 当端点，实际 %v", c.src, c.bad, urls)
		}
	}
}

// TestParamsDoNotRewriteURL 锁定「参数名不写进 URL」。
//
// 早期实现会把 axios 的 params 补成 `/api/list?page=&size=`，
// 那是一个源码里不存在的地址，被抓取后可能 400 或返回第一页，
// 与真实调用结果不一致。参数名只能放在 Params 里。
func TestParamsDoNotRewriteURL(t *testing.T) {
	fn := adaptEngine(engineChain(JSEngineAuto))
	reqs, ok := fn(`axios.get("/api/list",{params:{page:1,size:20}});`)
	if !ok || len(reqs) == 0 {
		t.Fatal("未能提取")
	}
	r := reqs[0]
	if strings.Contains(r.Raw, "?") {
		t.Fatalf("URL 被改写成了 %q，期望保持 /api/list", r.Raw)
	}
	if r.Raw != "/api/list" {
		t.Fatalf("URL = %q，期望 /api/list", r.Raw)
	}
	if len(r.Params) != 2 {
		t.Fatalf("参数名应为 [page size]，实际 %v", r.Params)
	}
}

// TestAdaptEngineFallsBackOnEmptyOutput 锁定 Q-2 修正：引擎「解析
// 成功但零产出」应继续尝试链中下一个引擎——AST 引擎对压缩/非常规
// 语法可能合法解析却提不出请求，此时正则层还能提 2 段路径；
// 空产出直接返回等于放弃召回（以获取到 URL 资源为准）。
func TestAdaptEngineFallsBackOnEmptyOutput(t *testing.T) {
	fn := adaptEngine([]jsast.Engine{
		{Name: "first", Parse: func([]byte) ([]jsext.Request, error) { return nil, nil }}, // 成功但空
		{Name: "fallback", Parse: func([]byte) ([]jsext.Request, error) {
			return []jsext.Request{{URL: "/api/from-regex", Method: "GET"}}, nil
		}},
	})
	reqs, ok := fn("var x=1")
	if !ok {
		t.Fatal("应回退到第二个引擎并成功")
	}
	if len(reqs) != 1 || reqs[0].Raw != "/api/from-regex" || reqs[0].Source != "js-ast:fallback" {
		t.Fatalf("回退产出错误: %+v", reqs)
	}
}

// TestAdaptEngineLastEmptyIsFinal 锁定 Q-2 的边界：**末位**引擎的
// 「解析成功但零产出」是最终结论，不再回退正则——那代表源码确实
// 没有可提取地址，回退会把 AST 刻意排除的前缀碎片重新捞出来
// （见 TestVarLiteralNeedsEndpointShape 的 /api/v3）。
func TestAdaptEngineLastEmptyIsFinal(t *testing.T) {
	fn := adaptEngine([]jsast.Engine{
		{Name: "last", Parse: func([]byte) ([]jsext.Request, error) { return nil, nil }},
	})
	reqs, ok := fn(`var base="/api/v3"`)
	if !ok {
		t.Fatal("末位引擎解析成功，应返回 ok=true（不回退正则）")
	}
	if len(reqs) != 0 {
		t.Fatalf("应接受空产出，实际 %+v", reqs)
	}
}
