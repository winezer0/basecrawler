package goja

import (
	"strings"
	"testing"

	"github.com/winezer0/basecrawler/internal/jsext"
)

func TestFunctionInvocationEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		conditional  bool
	}{
		{"top level", `fetch('/api/target')`, false},
		{"declaration only", `function load(){fetch('/api/target')}`, true},
		{"arrow only", `const load=()=>fetch('/api/target')`, true},
		{"direct", `function load(){fetch('/api/target')}load()`, false},
		{"hoisted", `load();function load(){fetch('/api/target')}`, false},
		{"initialized arrow", `const load=()=>fetch('/api/target');load()`, false},
		{"arrow before init", `load();const load=()=>fetch('/api/target')`, true},
		{"iife", `(function(){fetch('/api/target')})()`, false},
		{"arrow iife", `(()=>fetch('/api/target'))()`, false},
		{"nested direct", `function outer(){function inner(){fetch('/api/target')}inner()}outer()`, false},
		{"conditional call", `function load(){fetch('/api/target')}if(unknown)load()`, true},
		{"event", `function load(){fetch('/api/target')}document.addEventListener('click',load)`, true},
		{"promise callback", `Promise.resolve().then(()=>fetch('/api/target'))`, true},
		{"unknown argument", `function load(x){fetch('/api/target')}load(unknown)`, true},
		{"literal argument", `function load(x){fetch('/api/target')}load('red')`, false},
		{"unknown default", `function load(x=unknown){fetch('/api/target')}load()`, true},
		{"reassigned", `function load(){fetch('/api/target')}load=other;load()`, true},
		{"shadowed", `function load(){fetch('/api/target')}function f(load){load()}f()`, true},
		{"unentered cycle", `function a(){b();fetch('/api/target')}function b(){a()}`, true},
		{"generator", `function* load(){fetch('/api/target')}load()`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests, err := Extract([]byte(tc.source))
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, request := range requests {
				if request.URL == "/api/target" && request.Evidence == jsext.EvidenceCall {
					found = true
					if request.Conditional != tc.conditional {
						t.Fatalf("conditional=%v want %v: %+v", request.Conditional, tc.conditional, request)
					}
				}
			}
			if !found {
				t.Fatalf("request lost: %+v", requests)
			}
		})
	}
}

func TestFunctionInvocationBudgetPreservesClues(t *testing.T) {
	source := strings.Repeat("(()=>{});", invocationMaxFunctions+1) + `function load(){fetch('/api/target')}`
	requests, err := Extract([]byte(source))
	if err == nil {
		t.Fatal("missing budget diagnostic")
	}
	for _, request := range requests {
		if request.URL == "/api/target" && request.Conditional {
			return
		}
	}
	t.Fatalf("conditional request lost: %+v", requests)
}
