package crawler

import (
	"crypto/sha256"
	"math"
	"mime"
	"net/url"
	"strconv"
	"strings"

	"github.com/winezer0/basecrawler/fetcher"
)

// ResponseAssessment describes a response suspicion, independently of discovery certainty.
type ResponseAssessment struct {
	Code         string   `json:"code"`
	ReferenceURL string   `json:"reference_url"`
	Evidence     []string `json:"evidence"`
}

func responseFingerprint(res *fetcher.Response) [32]byte {
	mediaType, _, err := mime.ParseMediaType(res.ContentType)
	if err != nil || res.StatusCode != 200 || res.Truncated || len(res.Body) == 0 || mediaType != "text/html" {
		return [32]byte{}
	}
	return sha256.Sum256(res.Body)
}

func responseOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

func expectsJSON(headers map[string]string) bool {
	jsonAccepted := false
	for name, value := range headers {
		if !strings.EqualFold(name, "Accept") {
			continue
		}
		for _, item := range strings.Split(value, ",") {
			kind, params, err := mime.ParseMediaType(strings.TrimSpace(item))
			if err != nil {
				return false
			}
			quality := 1.0
			if q, ok := params["q"]; ok {
				quality, err = strconv.ParseFloat(q, 64)
				if err != nil || math.IsNaN(quality) || quality < 0 || quality > 1 {
					return false
				}
			}
			if quality <= 0 {
				continue
			}
			if kind == "text/html" || kind == "application/xhtml+xml" || strings.Contains(kind, "*") {
				return false
			}
			if kind == "application/json" {
				jsonAccepted = true
			}
		}
	}
	return jsonAccepted
}

// assessResponses uses only observed seed responses and explicit JSON expectations.
// It sends no probes and retains fixed-size hashes rather than response bodies.
func assessResponses(attempts []RequestAttempt) {
	type key struct {
		origin string
		digest [32]byte
	}
	references := map[key]string{}
	for _, a := range attempts {
		if a.Source != "seed" || a.State != "complete" || a.Error != "" || a.bodyFingerprint == ([32]byte{}) {
			continue
		}
		k := key{responseOrigin(a.FinalURL), a.bodyFingerprint}
		if previous := references[k]; previous == "" || a.FinalURL < previous {
			references[k] = a.FinalURL
		}
	}
	for i := range attempts {
		a := &attempts[i]
		a.ResponseAssessment = nil
		if a.State != "complete" || a.Error != "" || a.bodyFingerprint == ([32]byte{}) || !expectsJSON(a.AuthoredHeaders) {
			continue
		}
		ref := references[key{responseOrigin(a.FinalURL), a.bodyFingerprint}]
		if ref == "" || ref == a.FinalURL {
			continue
		}
		a.ResponseAssessment = &ResponseAssessment{Code: "suspected_spa_fallback", ReferenceURL: ref,
			Evidence: []string{"explicit_json_accept", "html_response", "body_identical_to_same_origin_seed"}}
	}
}
