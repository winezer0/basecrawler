package crawler

import (
	"bytes"
	"testing"

	"github.com/winezer0/basecrawler/fetcher"
)

func TestResponseAssessmentRepeatedSnapshotIsolation(t *testing.T) {
	c, err := New(testNoProbeOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	digest := responseFingerprint(&fetcher.Response{StatusCode: 200, ContentType: "text/html", Body: []byte("shell")})
	c.requestAttempts = map[string]RequestAttempt{
		"seed": {Source: "seed", State: "complete", FinalURL: "https://example.test/", bodyFingerprint: digest},
		"api":  {State: "complete", RequestedURL: "https://example.test/api", FinalURL: "https://example.test/api", AuthoredHeaders: map[string]string{"Accept": "application/json"}, bodyFingerprint: digest},
	}
	first := c.Completion()
	second := c.Completion()
	for i := range first.Requests {
		if first.Requests[i].ResponseAssessment != nil {
			first.Requests[i].ResponseAssessment.Evidence[0] = "mutated"
			if second.Requests[i].ResponseAssessment.Evidence[0] == "mutated" {
				t.Fatal("assessment snapshots alias")
			}
		}
	}
	for _, a := range c.requestAttempts {
		if a.ResponseAssessment != nil {
			t.Fatal("snapshot changed stored attempts")
		}
	}
}

func TestResponseAssessmentMultipleSeedsDeterministic(t *testing.T) {
	digest := responseFingerprint(&fetcher.Response{StatusCode: 200, ContentType: "text/html", Body: []byte("shell")})
	for _, reverse := range []bool{false, true} {
		a := RequestAttempt{Source: "seed", State: "complete", FinalURL: "https://example.test/a", bodyFingerprint: digest}
		z := a
		z.FinalURL = "https://example.test/z"
		if reverse {
			a, z = z, a
		}
		candidate := RequestAttempt{State: "complete", FinalURL: "https://example.test/api", AuthoredHeaders: map[string]string{"Accept": "application/json"}, bodyFingerprint: digest}
		attempts := []RequestAttempt{a, z, candidate}
		assessResponses(attempts)
		got := attempts[2].ResponseAssessment
		if got == nil || got.ReferenceURL != "https://example.test/a" {
			t.Fatalf("unexpected reference %+v", got)
		}
		attempts[2].AuthoredHeaders = nil
		assessResponses(attempts)
		if attempts[2].ResponseAssessment != nil {
			t.Fatal("stale assessment survived reevaluation")
		}
	}
}

func BenchmarkResponseFingerprint(b *testing.B) {
	response := &fetcher.Response{StatusCode: 200, ContentType: "text/html", Body: bytes.Repeat([]byte("x"), 64*1024)}
	b.SetBytes(int64(len(response.Body)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		responseFingerprint(response)
	}
}

func BenchmarkResponseAssessmentAllMarked(b *testing.B) {
	digest := responseFingerprint(&fetcher.Response{StatusCode: 200, ContentType: "text/html", Body: []byte("shell")})
	attempts := make([]RequestAttempt, 1000)
	attempts[0] = RequestAttempt{Source: "seed", State: "complete", FinalURL: "https://example.test/", bodyFingerprint: digest}
	for i := 1; i < len(attempts); i++ {
		attempts[i] = RequestAttempt{State: "complete", FinalURL: "https://example.test/api", AuthoredHeaders: map[string]string{"Accept": "application/json"}, bodyFingerprint: digest}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		assessResponses(attempts)
	}
}

func TestJSONExpectationMediaRanges(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"application/json", true}, {"application/json;q=0", false},
		{"application/json, text/html;q=0", true},
		{"application/json, text/html;q=0.1", false},
		{"application/json, */*", false}, {"application/json;q=invalid", false},
		{"application/json;q=2", false}, {"application/jsonp", false},
		{"application/json;q=NaN", false},
	} {
		t.Run(tc.value, func(t *testing.T) {
			if got := expectsJSON(map[string]string{"Accept": tc.value}); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func BenchmarkResponseAssessment(b *testing.B) {
	digest := responseFingerprint(&fetcher.Response{StatusCode: 200, ContentType: "text/html", Body: []byte("shell")})
	attempts := make([]RequestAttempt, 1000)
	attempts[0] = RequestAttempt{Source: "seed", State: "complete", FinalURL: "https://example.test/", bodyFingerprint: digest}
	for i := 1; i < len(attempts); i++ {
		attempts[i] = RequestAttempt{State: "complete", FinalURL: "https://example.test/route", bodyFingerprint: digest}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		assessResponses(attempts)
	}
}

func TestResponseAssessmentConservative(t *testing.T) {
	digest := responseFingerprint(&fetcher.Response{StatusCode: 200, ContentType: "text/html", Body: []byte("<html>shell</html>")})
	for _, tc := range []struct {
		name, accept, target string
		status               int
		want                 bool
	}{
		{"json mismatch", "application/json", "https://example.test/api", 200, true},
		{"normal route", "text/html", "https://example.test/guide", 200, false},
		{"unknown expectation", "", "https://example.test/api", 200, false},
		{"other origin", "application/json", "https://other.test/api", 200, false},
		{"auth page", "application/json", "https://example.test/api", 401, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seed := RequestAttempt{Source: "seed", FinalURL: "https://example.test/", State: "complete", bodyFingerprint: digest}
			response := &fetcher.Response{StatusCode: tc.status, ContentType: "text/html", Body: []byte("<html>shell</html>")}
			a := RequestAttempt{FinalURL: tc.target, State: "complete", AuthoredHeaders: map[string]string{"Accept": tc.accept}, bodyFingerprint: responseFingerprint(response)}
			attempts := []RequestAttempt{seed, a}
			assessResponses(attempts)
			if (attempts[1].ResponseAssessment != nil) != tc.want {
				t.Fatalf("assessment=%+v", attempts[1].ResponseAssessment)
			}
		})
	}
}

func TestResponseFingerprintRejectsIncompleteOrNonHTML(t *testing.T) {
	for _, response := range []fetcher.Response{
		{StatusCode: 200, ContentType: "text/html", Body: []byte("shell"), Truncated: true},
		{StatusCode: 404, ContentType: "text/html", Body: []byte("shell")},
		{StatusCode: 200, ContentType: "application/json", Body: []byte("shell")},
		{StatusCode: 200, ContentType: "text/html-invalid", Body: []byte("shell")},
		{StatusCode: 200, ContentType: "text/html"},
	} {
		if responseFingerprint(&response) != ([32]byte{}) {
			t.Fatalf("unexpected fingerprint: %+v", response)
		}
	}
}

func TestResponseAssessmentDoesNotMatchDifferentBodiesOrRedirectToSeed(t *testing.T) {
	seedDigest := responseFingerprint(&fetcher.Response{StatusCode: 200, ContentType: "text/html", Body: []byte("shell")})
	otherDigest := responseFingerprint(&fetcher.Response{StatusCode: 200, ContentType: "text/html", Body: []byte("dynamic shell")})
	seed := RequestAttempt{Source: "seed", State: "complete", FinalURL: "https://example.test/", bodyFingerprint: seedDigest}
	for _, candidate := range []RequestAttempt{
		{State: "complete", FinalURL: "https://example.test/api", bodyFingerprint: otherDigest},
		{State: "complete", RequestedURL: "https://example.test/api", FinalURL: "https://example.test/", bodyFingerprint: seedDigest},
	} {
		candidate.AuthoredHeaders = map[string]string{"Accept": "application/json"}
		attempts := []RequestAttempt{candidate, seed}
		assessResponses(attempts)
		if attempts[0].ResponseAssessment != nil {
			t.Fatalf("unexpected assessment %+v", attempts[0].ResponseAssessment)
		}
	}
}
