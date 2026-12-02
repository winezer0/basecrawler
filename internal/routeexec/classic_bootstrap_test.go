package routeexec

import (
	"errors"
	"testing"
)

func TestClassicDocumentExecutionPreservesGlobalOrderAndDefer(t *testing.T) {
	opts := ExecOptions{
		SourceURL:   "https://example.test/page#basecrawler-html-classic-entry",
		DocumentURL: "https://example.test/page", DocumentBase: "https://example.test/assets/",
		DocumentHTML: []byte(`<script>var order=['first'];</script><script defer src="later.js"></script><script src="main.js"></script><template><script>throw Error('inert')</script></template><script type="application/json">throw Error('data')</script><script nomodule>throw Error('legacy')</script>`),
		Modules: map[string][]byte{
			"https://example.test/assets/main.js":  []byte(`order.push('main');`),
			"https://example.test/assets/later.js": []byte(`if(order.join(',')!=='first,main')throw Error('order');fetch('/'+order.join('-'));`),
		},
	}
	got, err := ExtractByExec([]byte(`export const documentEntry=true;`), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/first-main" || got.Requests[0].Evidence != "executed-request-call" {
		t.Fatalf("requests=%+v", got.Requests)
	}
}

func TestClassicDocumentMissingInputDoesNotExecuteLaterScripts(t *testing.T) {
	var requested string
	opts := ExecOptions{SourceURL: "https://example.test/#basecrawler-html-classic-entry",
		DocumentURL: "https://example.test/", DocumentHTML: []byte(`<script src="/missing.js"></script><script>fetch('/must-wait');</script>`),
		OnDependency: func(dependency string) { requested = dependency },
	}
	got, err := ExtractByExec([]byte(`export const documentEntry=true;`), opts)
	if !errors.Is(err, ErrDependencyPending) || requested != "https://example.test/missing.js" || len(got.Requests) != 0 {
		t.Fatalf("got=%+v err=%v dependency=%s", got, err, requested)
	}
}

func TestClassicDocumentDynamicImportResolvesFromScript(t *testing.T) {
	opts := ExecOptions{
		SourceURL:    "https://example.test/page#basecrawler-html-classic-entry",
		DocumentURL:  "https://example.test/page",
		DocumentHTML: []byte(`<script src="/assets/main.js"></script><script>if(shared!==7)throw Error('global lost');</script>`),
		Modules: map[string][]byte{
			"https://example.test/assets/main.js": []byte(`var shared=7; import('./lazy.js').then(function(m){fetch(m.endpoint);});`),
			"https://example.test/assets/lazy.js": []byte(`export const endpoint='/api/lazy';`),
		},
	}
	got, err := ExtractByExec([]byte(`export const documentEntry=true;`), opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range got.Requests {
		if request.Raw == "https://example.test/api/lazy" {
			return
		}
	}
	t.Fatalf("missing imported endpoint: %+v", got.Requests)
}
