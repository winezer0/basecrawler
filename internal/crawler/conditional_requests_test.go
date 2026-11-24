package crawler

import (
	"github.com/winezer0/basecrawler/base"
	"net/url"
	"testing"
)

func TestConditionalRequestsRequirePageContextToWait(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		page, exec, noise, wait bool
	}{
		{"page", true, true, true, true},
		{"standalone-map", false, true, true, false},
		{"execution-disabled", true, false, true, false},
		{"noise-filter-disabled", true, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := testNoProbeOptions()
			opts.RouteExec = tc.exec
			opts.NoiseFilter = tc.noise
			var discoveries []Result
			opts.OnDiscovery = func(r Result) { discoveries = append(discoveries, r) }
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			origin, _ := url.Parse("https://example.test/page")
			c.frontier.AddSeed(origin)
			request := base.Request{Raw: "/api/item", Method: "GET", Source: "js-ast:goja", Evidence: "request-call", Conditional: true, Confidence: "certain"}
			tasks := c.toTasks([]base.Request{request}, origin, 1, origin.String(), tc.page)
			if tc.wait {
				if len(tasks) != 0 || len(discoveries) != 1 || !discoveries[0].Conditional || discoveries[0].Confidence != "clue" {
					t.Fatalf("conditional evidence lost or dispatched: %+v %+v", tasks, discoveries)
				}
				pending := c.Completion().Unvisited
				if len(pending) != 1 || pending[0].Reason != "conditional_execution_unresolved" {
					t.Fatalf("unresolved condition not recorded: %+v", pending)
				}
			} else if len(tasks) != 1 {
				t.Fatalf("standalone extraction/disabled execution changed: %+v", tasks)
			}
		})
	}
}

func TestRuntimeCallPromotesPendingConditionalTarget(t *testing.T) {
	opts := testNoProbeOptions()
	opts.NoiseFilter = true
	opts.RouteExec = true
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	origin, _ := url.Parse("https://example.test/page")
	c.frontier.AddSeed(origin)
	static := base.Request{Raw: "/api/item", Method: "GET", Source: "js-ast:goja", Evidence: "request-call", Conditional: true, Confidence: "certain"}
	if tasks := c.toTasks([]base.Request{static}, origin, 1, origin.String(), true); len(tasks) != 0 {
		t.Fatal(tasks)
	}
	runtime := base.Request{Raw: static.Raw, Method: "GET", Source: "js-exec:request", Evidence: "executed-request-call", Headers: map[string]string{"X-Component-Proof": "real"}}
	tasks := c.toTasks([]base.Request{runtime}, origin, 1, origin.String(), true)
	if len(tasks) != 1 || tasks[0].headers["X-Component-Proof"] != "real" {
		t.Fatalf("runtime promotion blocked: %+v", tasks)
	}
	c.trackPending(tasks)
	pending := c.Completion().Unvisited
	if len(pending) != 1 || pending[0].QueueState != "queued" {
		t.Fatalf("pending target not promoted: %+v", pending)
	}
}

func TestConditionalAndUnconditionalEvidenceRemainDistinct(t *testing.T) {
	var rows []Result
	opts := testNoProbeOptions()
	opts.OnDiscovery = func(r Result) { rows = append(rows, r) }
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	origin, _ := url.Parse("https://example.test/page")
	c.frontier.AddSeed(origin)
	req := base.Request{Raw: "/api/item", Source: "js-ast:goja", Evidence: "request-call", Conditional: true}
	c.recordDiscovery(req, origin, 1, origin.String())
	req.Conditional = false
	c.recordDiscovery(req, origin, 1, origin.String())
	if len(rows) != 2 || !rows[0].Conditional || rows[1].Conditional {
		t.Fatalf("execution contexts merged: %+v", rows)
	}
}
