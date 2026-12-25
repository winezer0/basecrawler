package goja

import (
	"github.com/winezer0/basecrawler/internal/jsext"
	"testing"
)

func TestComputedNavigationPreservesConditionalReturnEvidence(t *testing.T) {
	src := `const base="/reports/", preview="https://preview.example.test";function show(){window.open(function(){const {protocol:p,hostname:h}=window.location;return local ? preview+base : ` + "`${p}//${h}${base}`" + `}(),"_blank","noopener");}`
	requests, err := Extract([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range requests {
		if r.URL == "/reports/" && r.Evidence == jsext.EvidenceNavigation {
			found = true
			if r.Method != "GET" || !r.Conditional || r.Confidence != "clue" {
				t.Fatalf("unobserved navigation promoted: %+v", r)
			}
		}
	}
	if !found {
		t.Fatalf("missing navigation return path: %+v", requests)
	}
}

func TestComputedNavigationDoesNotGuessUnknownPaths(t *testing.T) {
	for _, src := range []string{
		`window.open((function(){return window.location.origin + "/items/" + unknownId})());`,
		`window.open((function(){return unrelated()})());`,
		`const unused="/reports/";`,
		`function f(window){window.open((()=>"/reports/")());}`,
		`window.open((function(){let {hostname:h,protocol:p}=window.location;h=otherHost;return p+"//"+h+"/reports/"})());`,
		`function f(document){window.open((function(){const {host:h}=document.location;return "//"+h+"/reports/"})());}`,
	} {
		requests, err := Extract([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range requests {
			if r.Evidence == jsext.EvidenceNavigation {
				t.Fatalf("unknown expression invented navigation: %s: %+v", src, r)
			}
		}
	}
}

func TestComputedNavigationInNestedModuleAndFunctionReference(t *testing.T) {
	src := `(function(e,t,a){const page="/reports/",preview="https://preview.example.test";function component(){const handler=()=>window.open(function(){const {protocol:e,hostname:t}=window.location;return /localhost/.test(t)?preview+page:` + "`${e}//${t}${page}`" + `}(),"_blank");}const destination=()=>"/help/";window.open(destination());})()`
	requests, err := Extract([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"/reports/": false, "/help/": false}
	for _, r := range requests {
		if _, ok := want[r.URL]; ok && r.Evidence == jsext.EvidenceNavigation && r.Conditional && r.Confidence == "clue" {
			want[r.URL] = true
		}
	}
	for path, found := range want {
		if !found {
			t.Errorf("missing navigation %s: %+v", path, requests)
		}
	}
}
