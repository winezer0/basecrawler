package goja

import (
	"strings"
	"testing"

	"github.com/winezer0/basecrawler/internal/jsext"
)

// TestPortedExtractBoundaries retains extraction and incomplete-source regressions.
func TestPortedExtractBoundaries(t *testing.T) {
	cases := []struct {
		name    string
		src     string
		wantErr bool
		wantN   int // -1 表示不关心
	}{
		{
			name:  "合法 fetch 调用",
			src:   `fetch("/api/orders?limit=20")`,
			wantN: 1,
		},
		{
			name:  "空产出（纯计算无请求）",
			src:   `var a=1;function f(x){return x*2}console.log(f(a))`,
			wantN: 0,
		},
		{
			name: "语法错误容错不报错",
			src:  `function broken( { return`,
			// Incomplete source must report an error without inventing URLs.
			wantErr: true,
			wantN:   0,
		},
		{
			name: "ESM 不拒绝",
			src:  "import x from \"./mod.js\";\nfetch(\"/api/y\")",
			// 与 goja 的关键差异：import 语句本身也作为 URL 产出
			wantErr: false,
			wantN:   2,
		},
		{
			name:  "空输入",
			src:   ``,
			wantN: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reqs, err := Extract([]byte(tc.src))
			if tc.wantErr != (err != nil) {
				t.Fatalf("err = %v, wantErr = %v", err, tc.wantErr)
			}
			if tc.wantN >= 0 && len(reqs) != tc.wantN {
				t.Errorf("产出 %d 条, want %d: %+v", len(reqs), tc.wantN, reqs)
			}
		})
	}
}

func TestPortedDatasetBuiltFetchResolvesFrameworkEndpoint(t *testing.T) {
	src := []byte(`
const endpoint = ` + "`/${node.dataset.apiRoot}/${node.dataset.apiName}`" + `;
fetch(endpoint);
jsx("button", {id: "load-data", "data-api-root": "api", "data-api-name": "catalog"});
jsx("button", {id: "unrelated", "data-api-root": "assets", "data-api-name": "panel"});
`)
	reqs, err := Extract(src)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, req := range reqs {
		got[req.URL] = true
	}
	for _, want := range []string{"/api/catalog", "/assets/panel"} {
		if !got[want] {
			t.Errorf("missing dataset-driven request %s; got %+v", want, reqs)
		}
	}
}

func TestPortedDatasetValuesAloneDoNotBecomeRequests(t *testing.T) {
	reqs, err := Extract([]byte(`jsx("button", {"data-api-root":"api", "data-api-name":"catalog"});`))
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range reqs {
		if req.URL == "/api/catalog" {
			t.Fatalf("DOM metadata without a dataset-backed request sink became a request: %+v", req)
		}
	}
}

func TestPortedDatasetRequestsAcrossFrameworkCompilerShapes(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"vue vnode", "const u=`/${n.dataset.apiRoot}/${n.dataset.apiName}`;fetch(u);createVNode('button',{\"data-api-root\":`api`,\"data-api-name\":`vue-item`})", "/api/vue-item"},
		{"angular attrs", `const u=` + "`/${n.dataset.apiRoot}/${n.dataset.apiName}`" + `;fetch(u);const attrs=["data-api-root","api","data-api-name","angular-item"]`, "/api/angular-item"},
		{"svelte html", `const u=` + "`/${n.dataset.apiRoot}/${n.dataset.apiName}`" + `;fetch(u);const html='<button data-api-root="api" data-api-name="svelte-item">'`, "/api/svelte-item"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reqs, err := Extract([]byte(tc.src))
			if err != nil {
				t.Fatal(err)
			}
			for _, req := range reqs {
				if req.URL == tc.want {
					return
				}
			}
			t.Fatalf("missing %s in %+v", tc.want, reqs)
		})
	}
}

func TestPortedStaticRequestWithEncodedPrefixAndJoinedRoute(t *testing.T) {
	src := []byte(`const prefix=String.fromCharCode(47,97,112,105,47);const route=["interaction","nested-scroll"].join("-");fetch(prefix+route);`)
	reqs, err := Extract(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range reqs {
		if req.URL == "/api/interaction-nested-scroll" {
			return
		}
	}
	t.Fatalf("failed to resolve constant request fragments: %+v", reqs)
}

func TestPortedStaticRequestWithStringConcat(t *testing.T) {
	src := []byte(`const origin="http://127.0.0.1:8090/api/";const site="framework-nextjs";fetch(origin.concat(site,"/catalog"));`)
	reqs, err := Extract(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range reqs {
		if req.URL == "http://127.0.0.1:8090/api/framework-nextjs/catalog" && req.Confidence == jsext.Certain {
			return
		}
	}
	t.Fatalf("string concat request was not resolved: %+v", reqs)
}

func TestPortedExtractCompiledNextClientActions(t *testing.T) {
	src := []byte(`function Actions() {
  const site = 'framework-nextjs';
  async function load() {
    return (await fetch("http://127.0.0.1:8090/api/".concat(site, "/catalog"))).text();
  }
  async function search(e) {
    e.preventDefault();
    return (await fetch("http://127.0.0.1:8090/api/".concat(site, "/search"), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ query: new FormData(e.currentTarget).get('query') })
    })).text();
  }
}`)
	reqs, err := Extract(src)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	want := map[string]struct {
		method string
		body   string
	}{
		"http://127.0.0.1:8090/api/framework-nextjs/catalog": {method: "GET"},
		"http://127.0.0.1:8090/api/framework-nextjs/search":  {method: "POST", body: "query"},
	}
	for _, req := range reqs {
		contract, ok := want[req.URL]
		if !ok {
			continue
		}
		if req.Method != contract.method {
			t.Errorf("%s method = %q, want %q", req.URL, req.Method, contract.method)
		}
		if contract.body != "" && strings.Join(req.JSONBodyParams, ",") != contract.body {
			t.Errorf("%s JSON body contract = %v, want [%s]", req.URL, req.JSONBodyParams, contract.body)
		}
		delete(want, req.URL)
	}
	if len(want) > 0 {
		t.Fatalf("compiled Next request calls were not extracted: missing=%v got=%+v", want, reqs)
	}
}

func TestPortedStringConcatRetainsUnknownURLTemplate(t *testing.T) {
	src := []byte(`fetch("/api/items/".concat(itemId,"/details"));`)
	reqs, err := Extract(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range reqs {
		if req.URL == "/api/items/EXPR/details" && req.Confidence == jsext.Template {
			return
		}
	}
	t.Fatalf("unknown concat value should remain a template: %+v", reqs)
}

// TestExtractInfersParams 锁定参数推断与 goja 对齐。
func TestPortedExtractInfersParams(t *testing.T) {
	cases := []struct {
		name       string
		src        string
		wantURL    string
		wantQuery  []string
		wantBody   []string
		wantMethod string
	}{
		{
			name:    "axios params 对象推断 query",
			src:     `axios.get("/api/search", {params: {q: "go", page: 2}})`,
			wantURL: "/api/search", wantQuery: []string{"q", "page"},
			wantMethod: "GET",
		},
		{
			name:    "axios post data 对象推断 body",
			src:     `axios.post("/api/items", {name: "x", email: "a@b.c"})`,
			wantURL: "/api/items", wantBody: []string{"name", "email"},
			wantMethod: "POST",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reqs, err := Extract([]byte(tc.src))
			if err != nil {
				t.Fatalf("Extract: %v", err)
			}
			if len(reqs) == 0 {
				t.Fatal("应有产出")
			}
			r := reqs[0]
			if r.URL != tc.wantURL {
				t.Errorf("URL = %q, want %q", r.URL, tc.wantURL)
			}
			if tc.wantMethod != "" && r.Method != tc.wantMethod {
				t.Errorf("Method = %q, want %q", r.Method, tc.wantMethod)
			}
			if strings.Join(r.QueryParams, ",") != strings.Join(tc.wantQuery, ",") {
				t.Errorf("QueryParams = %v, want %v", r.QueryParams, tc.wantQuery)
			}
			if strings.Join(r.BodyParams, ",") != strings.Join(tc.wantBody, ",") {
				t.Errorf("BodyParams = %v, want %v", r.BodyParams, tc.wantBody)
			}
		})
	}
}

func TestPortedExtractOfetchRequestContract(t *testing.T) {
	src := []byte(`const site = "framework-nuxt";
async function search(form) {
  return $fetch(` + "`http://127.0.0.1:8090/api/${site}/search`" + `, {
    method: "POST",
    body: { query: new FormData(form).get("query") }
  });
}`)
	reqs, err := Extract(src)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	for _, req := range reqs {
		if req.URL != "http://127.0.0.1:8090/api/framework-nuxt/search" {
			continue
		}
		if req.Method != "POST" {
			t.Fatalf("method = %q, want POST: %+v", req.Method, req)
		}
		if strings.Join(req.BodyParams, ",") != "query" {
			t.Fatalf("body params = %v, want [query]", req.BodyParams)
		}
		if strings.Join(req.JSONBodyParams, ",") != "query" {
			t.Fatalf("JSON body params = %v, want [query]", req.JSONBodyParams)
		}
		return
	}
	t.Fatalf("Nuxt $fetch request not extracted: %+v", reqs)
}
