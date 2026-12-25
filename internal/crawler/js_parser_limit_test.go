package crawler

import (
	"context"
	"errors"
	"github.com/winezer0/basecrawler/internal/jsext/goja"
	"testing"
)

func TestJSParserResourceStopMakesCompletionLimited(t *testing.T) {
	for _, tc := range []struct{ kind, code string }{{"source_limit", "js_parser_source_limit"}, {"incomplete", "js_parser_incomplete"}} {
		t.Run(tc.kind, func(t *testing.T) {
			c, e := New(testNoProbeOptions())
			if e != nil {
				t.Fatal(e)
			}
			defer c.Close()
			c.noteJSParserError("", &goja.AnalysisError{Kind: tc.kind, Err: errors.New("bounded analysis")})
			c.noteJSParserError("", errors.New("ordinary syntax fallback"))
			c.finishCompletion(context.Background(), nil)
			r := c.Completion()
			if r.Complete || r.Status != "limited" || len(r.Reasons) != 1 || r.Reasons[0].Code != tc.code || r.Reasons[0].Count != 1 {
				t.Fatalf("analysis boundary hidden: %+v", r)
			}
		})
	}
}
