package routeexec

import (
	"errors"
	"strings"
	"testing"
)

func TestStylesheetPolicyPreservesIndependentTasks(t *testing.T) {
	var dependencies []string
	opts := ExecOptions{
		SourceURL: "https://example.test/main.js", DocumentURL: "https://example.test/",
		DocumentHTML:        []byte(`<link rel="stylesheet" href="/theme.css"><button>Run</button>`),
		ExploreInteractions: true,
		StylesheetExcluded:  func(u string) bool { return strings.HasSuffix(u, ".css") },
		OnDependency:        func(u string) { dependencies = append(dependencies, u) },
	}
	got, err := ExtractByExec([]byte(`export const routes=[];
document.querySelector("button").onclick=()=>fetch("/must-not-click");
document.querySelector("link").onload=()=>fetch("/must-not-load");
fetch("/startup");setTimeout(()=>fetch("/independent-timer"),10);`), opts)
	if !errors.Is(err, ErrStylesheetExcluded) || errors.Is(err, ErrDependencyPending) {
		t.Fatalf("expected explicit policy boundary, got %v", err)
	}
	if !strings.Contains(err.Error(), "https://example.test/theme.css") {
		t.Fatalf("excluded dependency source lost: %v", err)
	}
	if len(dependencies) != 0 {
		t.Fatalf("excluded CSS requested as dependency: %v", dependencies)
	}
	want := map[string]bool{"https://example.test/startup": false, "https://example.test/independent-timer": false}
	for _, r := range got.Requests {
		if _, ok := want[r.Raw]; !ok {
			t.Fatalf("unexpected execution: %+v", r)
		}
		want[r.Raw] = true
	}
	for u, found := range want {
		if !found {
			t.Errorf("independent task missing: %s (%v)", u, err)
		}
	}
}

func TestStylesheetPolicyDoesNotInventSemantics(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"computed-style", `export const routes=[];if(getComputedStyle(document.querySelector("button")).display!=="none")fetch("/forbidden");`},
		{"geometry", `export const routes=[];if(document.querySelector("button").getBoundingClientRect().width>=0)fetch("/forbidden");`},
		{"css-module", `import styles from "./theme.module.css";export const routes=[];if(styles.button)fetch("/forbidden");`},
		{"side-effect-import", `import "./theme.css";export const routes=[];fetch("/forbidden");`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExtractByExec([]byte(tc.source), ExecOptions{
				SourceURL: "https://example.test/main.js", DocumentURL: "https://example.test/",
				DocumentHTML:       []byte(`<link rel="stylesheet" href="/theme.css"><button>Run</button>`),
				StylesheetExcluded: func(u string) bool { return strings.HasSuffix(u, ".css") },
			})
			if !errors.Is(err, ErrStylesheetExcluded) || len(got.Requests) != 0 {
				t.Fatalf("invented styles/exports: %+v, %v", got.Requests, err)
			}
		})
	}
}

func TestStylesheetPolicyDoesNotBlockOrdinaryScript(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];fetch("/independent");`), ExecOptions{
		SourceURL: "https://example.test/main.js", DocumentURL: "https://example.test/",
		DocumentHTML:       []byte(`<link rel="stylesheet" href="/theme.css">`),
		StylesheetExcluded: func(u string) bool { return strings.HasSuffix(u, ".css") },
	})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "https://example.test/independent" {
		t.Fatalf("ordinary script blocked: %+v %v", got.Requests, err)
	}
}
