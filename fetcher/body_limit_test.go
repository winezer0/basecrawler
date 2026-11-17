package fetcher

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestBodyLimitReportsActualTruncation(t *testing.T) {
	for _, tc := range []struct {
		body      string
		truncated bool
	}{{"1234", false}, {"12345", true}} {
		resp := &http.Response{Header: http.Header{}, Body: io.NopCloser(strings.NewReader(tc.body))}
		body, truncated, err := readBodyLimited(resp, 4)
		if err != nil || len(body) != 4 || truncated != tc.truncated {
			t.Fatalf("body=%q truncated=%v err=%v", body, truncated, err)
		}
	}
}
