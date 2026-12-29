package crawler

import (
	"encoding/json"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/fetcher"
)

// Both frozen and candidate test programs run these exact generated inputs.
func TestESMResourceWorkloads(t *testing.T) {
	for _, name := range []string{"independent-16", "module-count", "source-budget", "shared-pages", "long-chain", "cycle", "summary-budget"} {
		t.Run(name, func(t *testing.T) {
			type input struct {
				key, body string
				context   task
				templates []base.Request
			}
			var inputs []input
			add := func(key, body string) { inputs = append(inputs, input{key: key, body: body}) }
			switch name {
			case "independent-16", "module-count", "source-budget":
				count, padding := 16, 1024
				if name == "module-count" {
					count = 144
				}
				if name == "source-budget" {
					count, padding = 24, 128<<10
				}
				for i := 0; i < count; i++ {
					add(fmt.Sprintf("https://site.test/m-%03d.js", i), `export const tag='shared';`+strings.Repeat(" ", padding))
				}
			case "shared-pages":
				add("https://site.test/shared.js", `export const tag='shared'`)
				for i := 0; i < 16; i++ {
					page, _ := url.Parse(fmt.Sprintf("https://site.test/page-%d/", i))
					inputs = append(inputs, input{key: fmt.Sprintf("https://site.test/entry-%d.js", i), body: `import {tag} from './shared.js';fetch('./api?source='+tag)`, context: task{documentURL: page}, templates: []base.Request{{Raw: "./api?source=EXPR", Evidence: "request-call", Confidence: "template"}}})
				}
			case "long-chain":
				add("https://site.test/chain-12.js", `export const tag='shared'`)
				for i := 11; i >= 0; i-- {
					add(fmt.Sprintf("https://site.test/chain-%02d.js", i), fmt.Sprintf("export {tag} from './chain-%02d.js'", i+1))
				}
			case "cycle":
				add("https://site.test/a.js", `export {tag} from './b.js'`)
				add("https://site.test/b.js", `export {tag} from './a.js'`)
			case "summary-budget":
				var body strings.Builder
				for i := 0; i < 12; i++ {
					fmt.Fprintf(&body, "export const tag%d='%s';", i, strings.Repeat("x", 2048))
				}
				for i := 0; i < 12; i++ {
					add(fmt.Sprintf("https://site.test/summary-%d.js", i), body.String())
				}
			}
			opts := testNoProbeOptions()
			opts.RouteExec = false
			opts.MaxDepth = 5
			opts.MaxURLs = 1000
			runtime.GC()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			started := time.Now()
			c, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			seed, _ := url.Parse("https://site.test/")
			c.frontier.AddSeed(seed)
			for _, in := range inputs {
				u, _ := url.Parse(in.key)
				c.esmConstantTasks(&fetcher.Response{URL: u, StatusCode: 200, ContentType: "application/javascript", Body: []byte(in.body)}, in.context, in.templates)
			}
			if name == "shared-pages" {
				for i := 0; i < 16; i++ {
					for page := 1; page < 8; page++ {
						document, _ := url.Parse(fmt.Sprintf("https://site.test/page-%d-%d/", i, page))
						c.esmPageRequestTasks([]base.Request{{Raw: fmt.Sprintf("https://site.test/entry-%d.js", i), Kind: "chunk"}}, document, document, document, 0)
					}
				}
			}
			elapsed := time.Since(started)
			runtime.GC()
			runtime.ReadMemStats(&after)
			state := c.esmConstants
			if state == nil || len(state.modules) > 128 || state.bytes > 2<<20 || state.summaryBytes > 256<<10 || state.rowCount > 1024 || state.rowBytes > 256<<10 {
				t.Fatal("resource budget exceeded")
			}
			contexts := 0
			for _, values := range state.contexts {
				contexts += len(values)
				if len(values) > 8 {
					t.Fatal("context budget exceeded")
				}
			}
			if name == "module-count" && len(state.modules) != 128 {
				t.Fatalf("module cap: %d", len(state.modules))
			}
			if name == "source-budget" && len(state.modules) >= len(inputs) {
				t.Fatal("source cap not exercised")
			}
			if name == "shared-pages" && contexts < 128 {
				t.Fatalf("shared contexts missing: %d", contexts)
			}
			if name == "cycle" {
				for _, m := range state.modules {
					if len(m.exports) > 0 {
						t.Fatal("cycle guessed")
					}
				}
			}
			if name == "long-chain" && len(state.modules["https://site.test/chain-00.js"].exports) != 0 {
				t.Fatal("long chain guessed")
			}
			record := map[string]any{"workload": name, "modules": len(state.modules), "contexts": contexts, "source_bytes": state.bytes, "summary_bytes": state.summaryBytes, "request_rows": state.rowCount, "request_bytes": state.rowBytes, "elapsed_seconds": elapsed.Seconds(), "heap_after_gc_delta": int64(after.HeapAlloc) - int64(before.HeapAlloc), "total_alloc_delta": after.TotalAlloc - before.TotalAlloc}
			encoded, _ := json.Marshal(record)
			t.Log("ESM_METRIC " + string(encoded))
			runtime.KeepAlive(inputs)
			runtime.KeepAlive(c)
			c.Close()
		})
	}
}
