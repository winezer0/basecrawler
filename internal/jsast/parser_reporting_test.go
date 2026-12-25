package jsast

import (
	"errors"
	"testing"

	"github.com/winezer0/basecrawler/internal/jsext/goja"

	"github.com/winezer0/basecrawler/internal/jsext"
)

func TestAdaptReportingKeepsFallbackAndReportsStop(t *testing.T) {
	stop := &goja.AnalysisError{Kind: "source_limit", Err: errors.New("limit")}
	var reported []error
	parse := AdaptReporting([]Engine{
		{Name: "limited", Parse: func([]byte) ([]jsext.Request, error) { return nil, stop }},
		{Name: "fallback", Parse: func([]byte) ([]jsext.Request, error) {
			return []jsext.Request{{URL: "/api/kept", Method: "GET", Confidence: jsext.Certain, Evidence: jsext.EvidenceCall}}, nil
		}},
	}, func(err error) { reported = append(reported, err) })
	rows, ok := parse("source")
	if !ok || len(rows) != 1 || rows[0].Raw != "/api/kept" || rows[0].Method != "GET" || rows[0].Source != "js-ast:fallback" {
		t.Fatalf("fallback findings lost: %+v, %v", rows, ok)
	}
	if len(reported) != 1 || !errors.Is(reported[0], goja.ErrAnalysisIncomplete) {
		t.Fatalf("parser stop hidden: %v", reported)
	}
}

func TestAdaptReportingDoesNotClaimFailedParse(t *testing.T) {
	count := 0
	parse := AdaptReporting([]Engine{{Name: "failed", Parse: func([]byte) ([]jsext.Request, error) { return nil, errors.New("parse failed") }}}, func(error) { count++ })
	rows, ok := parse("source")
	if ok || len(rows) != 0 || count != 1 {
		t.Fatalf("failed parse treated as complete: %+v %v %d", rows, ok, count)
	}
}
