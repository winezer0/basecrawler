package routeexec

import (
	"crypto/sha256"
	"strconv"
	"sync"

	"github.com/dop251/goja"
)

const compileCacheMaxSourceBytes = 4 << 20

// CompileCache retains immutable programs only. No VM, exports or execution result is shared.
// Bounds apply to entry count and aggregate source/name bytes, not estimated heap size.
type CompileCache struct {
	mu      sync.Mutex
	entries map[[32]byte]*goja.Program
	bytes   int
	hits    int
	misses  int
}

func (c *CompileCache) get(key [32]byte) *goja.Program {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.entries[key]
	if p != nil {
		c.hits++
	} else {
		c.misses++
	}
	return p
}
func (c *CompileCache) put(key [32]byte, p *goja.Program, size int) {
	if c == nil || p == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[[32]byte]*goja.Program{}
	}
	if c.entries[key] != nil || len(c.entries) >= 64 || size < 0 || size > compileCacheMaxSourceBytes-c.bytes {
		return
	}
	c.entries[key] = p
	c.bytes += size
}
func compileCacheKey(name string, src []byte, limit int) [32]byte {
	h := sha256.New()
	h.Write(strconv.AppendInt(nil, int64(len(name)), 10))
	h.Write([]byte{0})
	h.Write([]byte(name))
	h.Write([]byte{0})
	h.Write(src)
	h.Write([]byte{0})
	for i := 0; i < 8; i++ {
		h.Write([]byte{byte(uint64(limit) >> uint(i*8))})
	}
	var key [32]byte
	copy(key[:], h.Sum(nil))
	return key
}

// CompileCacheStats reports bounded source accounting and reuse counts.
type CompileCacheStats struct {
	Hits        int `json:"hits"`
	Misses      int `json:"misses"`
	Entries     int `json:"entries"`
	SourceBytes int `json:"source_bytes"`
}

func (c *CompileCache) Stats() CompileCacheStats {
	if c == nil {
		return CompileCacheStats{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return CompileCacheStats{c.hits, c.misses, len(c.entries), c.bytes}
}
