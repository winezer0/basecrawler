package goja

import (
	"errors"
	"strings"
	"testing"
)

func TestMigratedModuleAndRecoveryContracts(t *testing.T) {
	for _, tc := range []struct{ name, source, url, method string }{
		{"async module", `import {post as send} from "axios";export const r=await send("/api/module",{name:"value"});`, "/api/module", "POST"},
		{"jsx event", `export default function Card(){return <button onClick={()=>fetch("/api/event")}>Go</button>}`, "/api/event", "GET"},
		{"encoded path", `const base=String.fromCharCode(47,97,112,105,47);fetch(base+["nested","route"].join("-"));`, "/api/nested-route", "GET"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := Extract([]byte(tc.source))
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range rows {
				if r.URL == tc.url && r.Method == tc.method && r.Evidence == "request-call" {
					if tc.name == "jsx event" && !r.Conditional {
						t.Fatal("event dependency lost")
					}
					return
				}
			}
			t.Fatalf("request lost: %+v", rows)
		})
	}
}

func TestRecoveryDoesNotReinstateInvalidatedOptions(t *testing.T) {
	rows, err := Extract([]byte(`const opts={method:"POST",body:JSON.stringify({secret:1})};opts.method=;fetch("/api/uncertain",opts);fetch("/api/after");`))
	if !errors.Is(err, ErrAnalysisIncomplete) {
		t.Fatalf("incomplete source hidden: %v", err)
	}
	found := false
	for _, r := range rows {
		if r.URL == "/api/uncertain" && r.Evidence == "request-call" {
			found = true
			if r.Method != "" || len(r.JSONBodyParams) > 0 || r.Confidence != "clue" {
				t.Fatalf("removed mutation invented a contract: %+v", r)
			}
		}
	}
	if !found {
		t.Fatal("recoverable evidence lost")
	}
}

func TestLoweringDoesNotInventImportsOrHTTPMethods(t *testing.T) {
	src := `import {get as read} from "lodash";export const x=await Promise.resolve("import z from './ghost.js'");read("/api/data");`
	rows, err := Extract([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.URL == "./ghost.js" && r.Kind == "chunk" {
			t.Fatal("string became import")
		}
		if r.URL == "/api/data" && r.Method != "" {
			t.Fatalf("lodash became HTTP: %+v", r)
		}
	}
}

func TestTruncatedSourceRetainsCluesWithoutGuessingRequests(t *testing.T) {
	src := `(()=>{fetch("/api/known");const partial="/api/not-finished`
	rows, err := Extract([]byte(src))
	if !errors.Is(err, ErrAnalysisIncomplete) {
		t.Fatal("missing incomplete error")
	}
	seen := false
	for _, r := range rows {
		if r.URL == "/api/known" {
			seen = true
		}
		if strings.Contains(r.URL, "not-finished") {
			t.Fatalf("unfinished literal promoted: %+v", r)
		}
		if r.Method != "" {
			t.Fatalf("damaged scope inferred request: %+v", r)
		}
	}
	if !seen {
		t.Fatal("downloaded literal lost")
	}
}

func TestLoweredModuleReferencesRetainEvidence(t *testing.T) {
	rows, err := Extract([]byte(`export const page=()=>import("./page.js");`))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.URL == "./page.js" && row.Kind == "chunk" && row.Method == "GET" && row.Evidence == "module-load" {
			return
		}
	}
	t.Fatalf("module evidence lost: %+v", rows)
}
