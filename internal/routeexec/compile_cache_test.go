package routeexec

import (
	"sync"
	"testing"
	"time"

	"github.com/dop251/goja"
)

func TestCompileCacheOnlySharesPrograms(t *testing.T) {
	cache := &CompileCache{}
	opts := ExecOptions{CompileCache: cache}.withDefaults()
	p1, e := compileClassicScript("https://example.test/shared.js", []byte(`var count=(typeof count==='undefined'?0:count)+1;`), opts, time.Now().Add(time.Second))
	if e != nil {
		t.Fatal(e)
	}
	p2, e := compileClassicScript("https://example.test/shared.js", []byte(`var count=(typeof count==='undefined'?0:count)+1;`), opts, time.Now().Add(time.Second))
	if e != nil || p1 != p2 {
		t.Fatal("program not reused", e)
	}
	for i := 0; i < 2; i++ {
		vm := goja.New()
		if _, e = vm.RunProgram(p2); e != nil {
			t.Fatal(e)
		}
		if vm.Get("count").ToInteger() != 1 {
			t.Fatal("VM globals shared")
		}
	}
	p3, e := compileClassicScript("https://example.test/shared.js", []byte(`var count=7;`), opts, time.Now().Add(time.Second))
	if e != nil || p3 == p1 {
		t.Fatal("changed source reused")
	}
	if cache.hits != 1 {
		t.Fatal(cache.hits)
	}
}
func TestCompileCacheDoesNotBypassBudgets(t *testing.T) {
	cache := &CompileCache{}
	o := ExecOptions{CompileCache: cache}.withDefaults()
	src := []byte(`var observed=1;`)
	if _, e := compileClassicScript("x", src, o, time.Now().Add(time.Second)); e != nil {
		t.Fatal(e)
	}
	o.MaxSourceBytes = 1
	if _, e := compileClassicScript("x", src, o, time.Now().Add(time.Second)); e == nil {
		t.Fatal("source limit bypassed")
	}
	o = ExecOptions{CompileCache: cache}.withDefaults()
	if _, e := compileClassicScript("x", src, o, time.Now().Add(-time.Second)); e == nil {
		t.Fatal("deadline bypassed")
	}
	for i := 0; i < 100; i++ {
		var key [32]byte
		key[0] = byte(i)
		cache.put(key, &goja.Program{}, 1)
	}
	if len(cache.entries) > 64 {
		t.Fatal("cache unbounded")
	}
}

func TestCompileCacheProgramIsConcurrentAndContextFree(t *testing.T) {
	o := ExecOptions{CompileCache: &CompileCache{}}.withDefaults()
	p, e := compileClassicScript("x", []byte(`var counter=1;var pattern=/x/g;pattern.test('xx');`), o, time.Now().Add(time.Second))
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			vm := goja.New()
			if _, e := vm.RunProgram(p); e != nil {
				t.Error(e)
			}
			if vm.Get("counter").ToInteger() != 1 {
				t.Error("shared global")
			}
			if vm.Get("pattern").ToObject(vm).Get("lastIndex").ToInteger() != 1 {
				t.Error("shared regexp state")
			}
		}()
	}
	wg.Wait()
}

func TestCompileCacheSourceAccountingBoundary(t *testing.T) {
	cache := &CompileCache{}
	first, second := [32]byte{1}, [32]byte{2}
	cache.put(first, &goja.Program{}, compileCacheMaxSourceBytes)
	cache.put(second, &goja.Program{}, 1)
	if stats := cache.Stats(); stats.Entries != 1 || stats.SourceBytes != compileCacheMaxSourceBytes {
		t.Fatalf("source bound exceeded: %+v", stats)
	}
	cache.put(second, &goja.Program{}, -1)
	if stats := cache.Stats(); stats.Entries != 1 || stats.SourceBytes != compileCacheMaxSourceBytes {
		t.Fatalf("invalid accounting admitted: %+v", stats)
	}
	other := &CompileCache{}
	other.put(first, &goja.Program{}, compileCacheMaxSourceBytes+1)
	if other.Stats().Entries != 0 {
		t.Fatal("oversized program retained")
	}
}
