package testfill

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/winezer0/basecrawler"
)

func TestCasesPerInterfaceDefaultAndOrdering(t *testing.T) {
	results := []basecrawler.Result{
		{URL: "https://site.test/api/users/{id}?page={page}", Method: "GET", Confidence: "template"},
		{URL: "https://site.test/api/users/:userId?page=1", Method: "GET", Confidence: "template"},
		{URL: "https://site.test/api/users/{id}", Method: "POST", Confidence: "template", JSONBodyParams: []string{"name"}},
	}
	reqs := GenerateRequests(results, Config{})
	if len(reqs) != 6 {
		t.Fatalf("got %d cases, want 3 for each of 2 interfaces: %+v", len(reqs), reqs)
	}
	for i, r := range reqs {
		wantMethod := "GET"
		if i%2 == 1 {
			wantMethod = "POST"
		}
		if r.Method != wantMethod || r.CaseIndex != i/2+1 || r.CaseLimit != 3 {
			t.Fatalf("not interleaved by interface: %+v", reqs)
		}
		if strings.Contains(r.SentURL(), "{") {
			t.Fatalf("unfilled case: %+v", r)
		}
	}
	if !reflect.DeepEqual(reqs, GenerateRequests(results, Config{})) {
		t.Fatal("case generation must be reproducible")
	}
}

func TestExplicitJSONContractNotStarvedByGenericDiscovery(t *testing.T) {
	rows := []basecrawler.Result{
		{URL: "https://site.test/api/users/EXPR", Method: "POST", Confidence: "template", Params: []string{"name"}},
		{URL: "https://site.test/api/users/{id}", Method: "POST", Confidence: "template", Params: []string{"name"}, JSONBodyParams: []string{"name"}},
	}
	for _, r := range GenerateRequests(rows, Config{}) {
		if r.Headers["Content-Type"] != "application/json" {
			t.Fatalf("generic contract consumed quota: %+v", r)
		}
	}
}

func TestCasesPerInterfaceOverridesAndNoDefaultGlobalCap(t *testing.T) {
	for _, n := range []int{1, 3, 5, 12} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			var results []basecrawler.Result
			for i := 0; i < 75; i++ {
				results = append(results, basecrawler.Result{
					URL: fmt.Sprintf("https://site.test/api/entity%d/{id}", i), Method: "GET", Confidence: "template",
				})
			}
			reqs := GenerateRequests(results, Config{CasesPerInterface: n})
			if len(reqs) != 75*n {
				t.Fatalf("got %d requests, want %d", len(reqs), 75*n)
			}
			counts, unique := map[string]int{}, map[string]bool{}
			for _, r := range reqs {
				counts[r.InterfaceID]++
				if unique[r.SentURL()] {
					t.Fatalf("repeated case: %s", r.SentURL())
				}
				unique[r.SentURL()] = true
			}
			for id, count := range counts {
				if count != n {
					t.Fatalf("%s: %d cases, want %d", id, count, n)
				}
			}
		})
	}
}

func TestCasesPerInterfaceQueryVariantsAndFixedInputs(t *testing.T) {
	results := []basecrawler.Result{
		{URL: "https://site.test/api/search?q=one", Method: "GET"},
		{URL: "https://site.test/api/search?q=two", Method: "GET"},
		{URL: "https://site.test/api/search?q=three", Method: "GET"},
		{URL: "https://site.test/api/search?q=four", Method: "GET"},
		{URL: "https://site.test/api/ping", Method: "GET"},
	}
	reqs := GenerateRequests(results, Config{})
	if len(reqs) != 4 {
		t.Fatalf("got %d cases, want 3 search variants and 1 fixed ping: %+v", len(reqs), reqs)
	}
	if reqs[1].GenerationNote != "insufficient_distinct_inputs" {
		t.Fatalf("fixed interface needs a reason for fewer cases: %+v", reqs[1])
	}
}

func TestCasesPerInterfaceCurlUsesActualEndpoint(t *testing.T) {
	results := []basecrawler.Result{
		{URL: "https://docs.test/page1", Kind: "curl", Raw: `curl https://api.test/users -X POST -d '{"name":"x"}'`},
		{URL: "https://docs.test/page2", Kind: "curl", Raw: `curl https://api.test/users -X POST -d '{"name":"y"}'`},
	}
	reqs := GenerateRequests(results, Config{})
	if len(reqs) != 3 {
		t.Fatalf("same curl endpoint must share a case budget: %+v", reqs)
	}
	for _, r := range reqs {
		if r.InterfaceID != "POST https://api.test/users" {
			t.Fatalf("wrong interface: %+v", r)
		}
	}
}

func TestCasesPerInterfaceExplicitGlobalBudgetIsInterleaved(t *testing.T) {
	results := []basecrawler.Result{
		{URL: "https://site.test/api/a/{id}", Method: "GET", Confidence: "template"},
		{URL: "https://site.test/api/b/{id}", Method: "GET", Confidence: "template"},
		{URL: "https://site.test/api/c/{id}", Method: "GET", Confidence: "template"},
	}
	reqs := GenerateRequests(results, Config{MaxRequests: 3})
	if len(reqs) != 3 {
		t.Fatalf("got %d cases", len(reqs))
	}
	for _, r := range reqs {
		if r.CaseIndex != 1 {
			t.Fatalf("global budget starved an interface: %+v", reqs)
		}
	}
}
