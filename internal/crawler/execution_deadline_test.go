package crawler

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestExecutionDeadlineKeepsStaticEvidence(t *testing.T) {
	c, e := New(testNoProbeOptions())
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	c.executionDeadline = time.Now().Add(time.Second)
	out := c.extractRouteGraph([]byte(esmExecBundle), "https://example.test/app.js")
	found := false
	for _, r := range out {
		if r.Raw == "/static" {
			found = true
		}
		if strings.Contains(r.Source, "exec") {
			t.Fatal("new execution started near deadline")
		}
	}
	if !found {
		t.Fatal("static evidence lost")
	}
	c.finishCompletion(context.Background(), nil)
	found = false
	for _, r := range c.Completion().Reasons {
		found = found || r.Code == "execution_deadline_deferred"
	}
	if !found {
		t.Fatal("deferred work not recorded")
	}
}
