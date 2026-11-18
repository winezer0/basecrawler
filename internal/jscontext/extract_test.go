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
