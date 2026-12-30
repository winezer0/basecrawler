package crawler

import (
	"crypto/sha256"
	"encoding/json"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"sync"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/fetcher"
	"github.com/winezer0/basecrawler/internal/jsast"
	"github.com/winezer0/basecrawler/internal/jsext"
	static "github.com/winezer0/basecrawler/internal/jsext/goja"
	"github.com/winezer0/basecrawler/parse"
)

type esmConstantModule struct {
	body         []byte
	url          *url.URL
	dependencies []string
	exports      map[string]string
	signature    [32]byte
	analyzed     [32]byte
	templates    bool
	rows         []base.Request
	contexts     map[string][32]byte
	rowBytes     int
}
type esmConstantState struct {
	mu           sync.Mutex
	modules      map[string]*esmConstantModule
	bytes        int
	summaryBytes int
	contexts     map[string]map[string]task
	rowBytes     int
	rowCount     int
}

// A cycle or an overlong chain cannot prove module initialization order.
func (s *esmConstantState) reaches(key, target string, depth int, seen map[string]bool) bool {
	if key == target || depth >= 8 {
		return true
	}
	if seen[key] {
		return false
	}
	seen[key] = true
	module := s.modules[key]
	if module == nil {
		return false
	}
	for _, dependency := range module.dependencies {
		ref, err := url.Parse(dependency)
		if err == nil && s.reaches(module.url.ResolveReference(ref).String(), target, depth+1, seen) {
			return true
		}
	}
	return false
}

func (s *esmConstantState) imports(m *esmConstantModule) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, dependency := range m.dependencies {
		ref, err := url.Parse(dependency)
		if err != nil {
			continue
		}
		// Bare package names require an import map and remain unresolved.
		if !ref.IsAbs() && !strings.HasPrefix(dependency, ".") && !strings.HasPrefix(dependency, "/") {
			continue
		}
		key := m.url.ResolveReference(ref).String()
		if s.reaches(key, m.url.String(), 0, map[string]bool{}) {
			continue
		}
		if other := s.modules[key]; other != nil && len(other.exports) > 0 {
			out[dependency] = other.exports
		}
	}
	return out
}

func (c *Crawler) esmConstantTasks(res *fetcher.Response, original task, requests []base.Request) []task {
	if !c.opts.ExtractJS || len(engineChain(c.opts.JSEngine)) == 0 || res.Truncated || res.StatusCode < 200 || res.StatusCode >= 300 || !parse.LooksLikeJS(res.ContentType, res.URL.Path) {
		return nil
	}
	c.mu.Lock()
	if c.esmConstants == nil {
		c.esmConstants = &esmConstantState{modules: map[string]*esmConstantModule{}, contexts: map[string]map[string]task{}}
	}
	state := c.esmConstants
	c.mu.Unlock()
	state.mu.Lock()
	defer state.mu.Unlock()
	key := res.URL.String()
	c.rememberESMContext(state, key, original)
	if _, ok := state.modules[key]; ok {
		return c.resolveESMContextTasks(state)
	}
	if len(state.modules) >= 128 || state.bytes+len(res.Body) > 2<<20 {
		c.noteCompletion("esm_constant_budget", 1)
		return nil
	}
	summary := static.SummarizeModule(res.Body, nil)
	m := &esmConstantModule{url: res.URL, dependencies: summary.Dependencies, exports: summary.Exports, signature: sha256.Sum256([]byte("{}")), contexts: map[string][32]byte{}}
	for _, r := range requests {
		m.templates = m.templates || r.Confidence == "template" && r.Evidence == "request-call"
	}
	if len(m.dependencies) == 0 && len(m.exports) == 0 {
		return nil
	}
	size := 0
	for name, value := range m.exports {
		size += len(name) + len(value)
	}
	if size > 32<<10 || state.summaryBytes+size > 256<<10 {
		c.noteCompletion("esm_constant_summary_budget", 1)
		m.exports = nil
	} else {
		state.summaryBytes += size
	}
	m.body = append([]byte(nil), res.Body...)
	state.modules[key] = m
	state.bytes += len(res.Body)
	keys := make([]string, 0, len(state.modules))
	for k := range state.modules {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for round := 0; round < 4; round++ {
		changed := false
		for _, key := range keys {
			mod := state.modules[key]
			imports := state.imports(mod)
			encoded, _ := json.Marshal(imports)
			signature := sha256.Sum256(encoded)
			if mod.signature == signature {
				continue
			}
			mod.signature = signature
			exports := static.ModuleConstants(mod.body, imports)
			size := 0
			for name, value := range exports {
				size += len(name) + len(value)
			}
			oldSize := 0
			for name, value := range mod.exports {
				oldSize += len(name) + len(value)
			}
			if size > 32<<10 || state.summaryBytes-oldSize+size > 256<<10 {
				c.noteCompletion("esm_constant_summary_budget", 1)
				continue
			}
			if !reflect.DeepEqual(exports, mod.exports) {
				state.summaryBytes += size - oldSize
				mod.exports = exports
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return c.resolveESMContextTasks(state)
}

func (c *Crawler) resolveESMContextTasks(state *esmConstantState) []task {
	var tasks []task
	keys := make([]string, 0, len(state.modules))
	for key := range state.modules {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		mod := state.modules[key]
		if !mod.templates || len(mod.dependencies) == 0 {
			continue
		}
		imports := state.imports(mod)
		encoded, _ := json.Marshal(imports)
		signature := sha256.Sum256(encoded)
		if len(imports) == 0 {
			continue
		}
		if signature != mod.analyzed {
			mod.analyzed = signature
			adapter := jsast.Adapt([]jsast.Engine{{Name: "goja:esm-constant", Parse: func(src []byte) ([]jsext.Request, error) { return static.ExtractWithImports(src, imports) }}})
			rows, ok := adapter(string(mod.body))
			if !ok {
				continue
			}
			state.rowBytes -= mod.rowBytes
			state.rowCount -= len(mod.rows)
			mod.rows = nil
			mod.rowBytes = 0
			for _, r := range rows {
				if r.Evidence == "request-call" && r.Confidence != "template" && r.Method == "GET" {
					encoded, _ := json.Marshal(r)
					if len(mod.rows) >= 256 || state.rowCount >= 1024 || mod.rowBytes+len(encoded) > 32<<10 || state.rowBytes+len(encoded) > 256<<10 {
						c.noteCompletion("esm_constant_request_budget", 1)
						break
					}
					mod.rows = append(mod.rows, r)
					mod.rowBytes += len(encoded)
					state.rowBytes += len(encoded)
					state.rowCount++
				}
			}
		}
		for contextKey, original := range state.contexts[key] {
			if mod.contexts[contextKey] == signature {
				continue
			}
			mod.contexts[contextKey] = signature
			requestBase := original.documentBase
			if requestBase == nil {
				requestBase = original.documentURL
			}
			certain := resolveDocumentRequestURLs(mod.rows, requestBase, original.documentURL)
			depth := original.depth + 1
			if c.opts.MaxDepth > 0 && depth > c.opts.MaxDepth {
				continue
			}
			next := c.toTasks(certain, mod.url, depth, mod.url.String(), original.documentURL != nil)
			for i := range next {
				next[i].documentURL = original.documentURL
				next[i].documentBase = original.documentBase
			}
			tasks = append(tasks, next...)
		}
	}
	return tasks
}
