package testfill

import (
	"github.com/winezer0/basecrawler"
	"testing"
)

func TestObservedQueryReplacesCoveredTemplate(t *testing.T) {
	for _, path := range []string{"state", "another/context"} {
		template := basecrawler.Result{URL: "https://site.test/" + path + "?variant=EXPR", Method: "GET", Confidence: "template", Evidence: "request-call"}
		actual := basecrawler.Result{URL: "https://site.test/" + path + "?variant=alpha", Method: "GET", Evidence: "executed-request-call", StatusCode: 200}
		requests := GenerateRequests([]basecrawler.Result{template, actual}, Config{})
		if len(requests) != 1 || requests[0].SentURL() != actual.URL {
			t.Fatalf("unnecessary guesses: %+v", requests)
		}
		actual.StatusCode = 400
		if len(GenerateRequests([]basecrawler.Result{template, actual}, Config{})) != 3 {
			t.Fatal("failed request must not suppress template")
		}
	}
}

func TestQueryInstanceRequiresMatchingContract(t *testing.T) {
	for _, test := range []struct {
		template, actual string
		want             bool
	}{
		{"/a?v=EXPR", "/a?v=real", true},
		{"/a?v=pre-EXPR", "/a?v=other", false},
		{"/a?v=EXPR&type=fixed", "/a?v=real&type=other", false},
		{"/a?v=EXPR", "/a?v=real&extra=1", false},
		{"/a?v=EXPR", "/b?v=real", false},
		{"/a?v=EXPR", "/a?v=EXPR", false},
		{"/a?v=EXPR&v=fixed", "/a?v=real&v=fixed", true},
		{"/a/EXPR?v=EXPR", "/a/id?v=real", false},
	} {
		if got := queryInstance("https://site.test"+test.template, "https://site.test"+test.actual); got != test.want {
			t.Errorf("%s %s: %v", test.template, test.actual, got)
		}
	}
}
