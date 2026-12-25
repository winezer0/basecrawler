package routeexec

import (
	"strings"
	"testing"
)

func TestUnhandledRejectionRetainsInitializationStack(t *testing.T) {
	_, err := ExtractByExec([]byte(`export const routes=[];function initialize(){Object.keys(undefined)}Promise.resolve().then(initialize);`), ExecOptions{SourceURL: "https://example.test/bootstrap.js"})
	if err == nil || !strings.Contains(err.Error(), "initialize") {
		t.Fatalf("initialization stack lost: %v", err)
	}
}
