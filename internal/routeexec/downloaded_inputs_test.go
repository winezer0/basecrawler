package routeexec

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
)

// Only complete, hash-verified saved responses enter the diagnostic fixture.
func loadReplayHTTPResponses(path string) (map[string]HTTPResponse, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var records []struct {
		Method         string            `json:"method"`
		URL            string            `json:"url"`
		RequestHeaders map[string]string `json:"request_headers"`
		Status         int               `json:"status"`
		Headers        map[string]string `json:"headers"`
		File           string            `json:"file"`
		SHA256         string            `json:"sha256"`
		Truncated      bool              `json:"truncated"`
	}
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, err
	}
	if len(records) > 512 {
		return nil, fmt.Errorf("response manifest count exceeds limit")
	}
	result := map[string]HTTPResponse{}
	total := 0
	for _, record := range records {
		body, err := os.ReadFile(record.File)
		if err != nil {
			return nil, err
		}
		hash := sha256.Sum256(body)
		total += len(body)
		if record.Truncated || record.Status < 200 || record.Status > 599 || record.Method != "GET" && record.Method != "HEAD" || len(body) > 4<<20 || total > 32<<20 || hex.EncodeToString(hash[:]) != record.SHA256 {
			return nil, fmt.Errorf("invalid saved response input")
		}
		key := ResponseKey(record.Method, record.URL, record.RequestHeaders)
		if _, exists := result[key]; exists {
			return nil, fmt.Errorf("duplicate saved response identity")
		}
		result[key] = HTTPResponse{URL: record.URL, Status: record.Status, Headers: record.Headers, Body: body}
	}
	return result, nil
}
