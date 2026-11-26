package jscontext

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestContextRequestsAcrossDomainsAndDeploymentPaths(t *testing.T) {
	for _, origin := range []string{"https://alpha.invalid", "http://beta.invalid:8080"} {
		for _, mount := range []string{"/", "/nested/app/"} {
			doc, _ := url.Parse(origin + mount + "examples/ui/")
			src := `function root(){var i=location.href.indexOf("examples/");return location.href.substr(0,i)};(function(file){if(!location.host)return;var x=new XMLHttpRequest;x.open("GET",root()+file,true);x.send()})("catalog.json");`
			got := Extract([]byte(src), doc, doc)
			if len(got) != 1 || got[0].Raw != origin+mount+"catalog.json" {
				t.Fatalf("%s %s: %+v", origin, mount, got)
			}
		}
	}
}

func TestObjectConfigurationAndUTF16Offsets(t *testing.T) {
	doc, _ := url.Parse("https://sample.invalid/p/")
	src := `const c={prefix:"/resources/",build:"random-47",lang:"fr"};const target=()=>c.prefix+c.build+"/"+c.lang+".json";fetch(target());const s="😀/root/";fetch(s.substring(s.indexOf("/"))+"items");`
	got := Extract([]byte(src), doc, doc)
	if len(got) != 2 || got[0].Raw != "https://sample.invalid/resources/random-47/fr.json" || got[1].Raw != "https://sample.invalid/root/items" {
		t.Fatalf("%+v", got)
	}
}

func TestUnknownAndShadowedInputsNeverProduceConcreteRequests(t *testing.T) {
	doc, _ := url.Parse("https://sample.invalid/page")
	for _, src := range []string{
		`function f(location){fetch(location.href+"/wrong")};f();`,
		`const fetch=(x)=>x;fetch("/not-network");`,
		`let p="/stale";if(unknown)p="/changed";fetch(p);`,
		`let c={url:"/stale"};mutate(c);fetch(c.url);`,
		`let c={url:"/stale"};c[key]="/changed";fetch(c.url);`,
		`function f(){if(false){var location;}fetch(location.href)};f();`,
		`const f=(x)=>f(x);fetch(f("/recursive"));`,
		`fetch("/api/"+unknown);`,
		`function unused(){fetch("/uncalled")};`,
		`setTimeout(()=>fetch("/not-evaluated"),0);`,
	} {
		if got := Extract([]byte(src), doc, doc); len(got) != 0 {
			t.Errorf("%s: %+v", src, got)
		}
	}
}

func TestBlockScopeAndExplicitMutations(t *testing.T) {
	doc, _ := url.Parse("https://sample.invalid/page")
	got := Extract([]byte(`let p="/right";{let p="/wrong";}fetch(p);function f(){var p="/first";{var p="/last";}fetch(p)}f();`), doc, doc)
	if len(got) != 2 || !strings.HasSuffix(got[0].Raw, "/right") || !strings.HasSuffix(got[1].Raw, "/last") {
		t.Fatalf("%+v", got)
	}
}

func TestNoDocumentDoesNotInventWindowLocation(t *testing.T) {
	if got := Extract([]byte(`fetch(location.origin+"/api")`), nil, nil); len(got) != 0 {
		t.Fatal(got)
	}
	doc, _ := url.Parse("https://sample.invalid/page")
	for i := 0; i < 5; i++ {
		src := fmt.Sprintf(`const cfg={base:%q};function path(s){return cfg.base+s};fetch(path(%q));`, fmt.Sprintf("/v%d/", i), fmt.Sprintf("item%d.json", i))
		if len(Extract([]byte(src), doc, doc)) != 1 {
			t.Fatal(src)
		}
	}
}

func TestURLSearchParamsContextInRegisteredCallbacks(t *testing.T) {
	for _, tc := range []struct {
		name, query, want string
	}{
		{name: "query value", query: "site=framework-vue", want: "framework-vue"},
		{name: "first repeated value", query: "site=first&site=second", want: "first"},
		{name: "fallback on missing key", query: "other=ignored", want: "fallback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			document, _ := url.Parse("https://app.invalid/?" + tc.query)
			src := `const site = new URLSearchParams(location.search).get("site") || "fallback";
async function search(event) {
  event.preventDefault();
  await fetch("/api/"+site+"/search", {method:"POST", headers:{"Content-Type":"application/json"}, body:JSON.stringify({query:new FormData(event.target).get("query")})});
}
createElement("form", {onSubmit: search});`
			got := Extract([]byte(src), document, document)
			if len(got) != 1 {
				t.Fatalf("requests = %+v, want one registered handler request", got)
			}
			request := got[0]
			if request.Raw != "https://app.invalid/api/"+tc.want+"/search" || request.Method != "POST" {
				t.Fatalf("request = %+v", request)
			}
			if len(request.JSONBodyParams) != 1 || request.JSONBodyParams[0] != "query" {
				t.Fatalf("body fields = %v, request=%+v, want [query]", request.JSONBodyParams, request)
			}
			if request.Headers["Content-Type"] != "application/json" {
				t.Fatalf("headers = %v", request.Headers)
			}
		})
	}
}

func TestContextCallbacksDoNotGuessUnregisteredOrMutatedValues(t *testing.T) {
	document, _ := url.Parse("https://app.invalid/?site=actual")
	for _, src := range []string{
		`let site = new URLSearchParams(location.search).get("site"); if (unknown) site = "changed"; const form={onSubmit:()=>fetch("/api/"+site,{method:"POST"})};`,
		`function unused(){fetch("/api/not-registered",{method:"POST"})}`,
		`const site = new URLSearchParams(location.search).get("site"); const form={onSubmit:()=>{if(unknown)fetch("/api/"+site,{method:"POST"})}};`,
	} {
		if got := Extract([]byte(src), document, document); len(got) != 0 {
			t.Errorf("speculative callback request for %s: %+v", src, got)
		}
	}
}

func TestContextScansNestedComponentEventHandlers(t *testing.T) {
	document, _ := url.Parse("https://app.invalid/?site=alpha")
	src := `function Component(){
 const site = new URLSearchParams(window.location.search).get("site") || "fallback";
 async function search(event){event.preventDefault(); await fetch("/api/"+site+"/search",{method:"POST"});}
 return createElement("form",{onSubmit:search});
}`
	got := Extract([]byte(src), document, document)
	if len(got) != 1 || got[0].Raw != "https://app.invalid/api/alpha/search" || got[0].Method != "POST" {
		t.Fatalf("nested component request = %+v", got)
	}
}

func TestContextScansClassRequestMethodsWithLocationValues(t *testing.T) {
	document, _ := url.Parse("https://app.invalid:4301/")
	src := `const site = location.port === "4301" ? "shop" : "guide";
class HomeComponent {
 async search(event) {
  event.preventDefault();
  await fetch("/api/"+site+"/search", {method:"POST", headers:{"Content-Type":"application/json"}, body:JSON.stringify({query:"blue"})});
 }
}`
	got := Extract([]byte(src), document, document)
	if len(got) != 1 {
		t.Fatalf("class request methods = %+v", got)
	}
	request := got[0]
	if request.Raw != "https://app.invalid:4301/api/shop/search" || request.Method != "POST" {
		t.Fatalf("class method request = %+v", request)
	}
	if len(request.JSONBodyParams) != 1 || request.JSONBodyParams[0] != "query" || request.Headers["Content-Type"] != "application/json" {
		t.Fatalf("request metadata = %+v", request)
	}
}

func TestContextScansReturnedRequestHandlersAndEventWrappers(t *testing.T) {
	document, _ := url.Parse("https://app.invalid/?site=vue-app")
	for _, src := range []string{
		`function setup(){const site=new URLSearchParams(location.search).get("site");async function search(event){event.preventDefault();await fetch("/api/"+site+"/search",{method:"POST"})}return {site,search}}`,
		`const site=new URLSearchParams(location.search).get("site");async function search(event){event.preventDefault();await fetch("/api/"+site+"/search",{method:"POST"})}listen(form,"submit",search);`,
	} {
		got := Extract([]byte(src), document, document)
		if len(got) != 1 || got[0].Raw != "https://app.invalid/api/vue-app/search" || got[0].Method != "POST" {
			t.Errorf("registered/returned handler request = %+v", got)
		}
	}
	if got := Extract([]byte(`log("click",()=>fetch("/api/not-an-event",{method:"POST"}))`), document, document); len(got) != 0 {
		t.Fatalf("unrelated string/callback call was treated as an event: %+v", got)
	}
}

func TestContextResolvesQueryValueInSetupReturnObject(t *testing.T) {
	document, _ := url.Parse("https://app.invalid/?site=vue-app")
	src := `const _sfc_main = { setup() {
 const site = new URLSearchParams(location.search).get("site") || import.meta.env.VITE_SITE_ID || "fallback";
 async function search(event) { event.preventDefault(); await fetch("/api/"+site+"/search", {method:"POST", body:JSON.stringify({query:"blue"})}); }
 const __returned__ = {site, search};
 return __returned__;
} };
function render(_ctx) { return createElementVNode("form", {onSubmit:_ctx.search}); }`
	got := Extract([]byte(src), document, document)
	if len(got) != 1 || got[0].Raw != "https://app.invalid/api/vue-app/search" || got[0].Method != "POST" || len(got[0].JSONBodyParams) != 1 || got[0].JSONBodyParams[0] != "query" {
		t.Fatalf("setup return handler request = %+v", got)
	}
}

func TestDownloadedContextScript(t *testing.T) {
	path := os.Getenv("JS_CONTEXT_FIXTURE")
	if path == "" {
		t.Skip("optional downloaded script")
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := url.Parse("https://todomvc.com/examples/react/dist/")
	got := Extract(src, doc, doc)
	for _, r := range got {
		t.Log(r.Method, r.Raw)
		if r.Raw == "https://todomvc.com/learn.json" {
			return
		}
	}
	t.Fatalf("downloaded script request not recovered: %+v", got)
}
