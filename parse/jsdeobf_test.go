package parse

import (
	"strings"
	"testing"
)

// TestFromJSDeobfEvalString 集成：eval 藏的接口路径经反混淆后被提取。
func TestFromJSDeobfEvalString(t *testing.T) {
	// \x2f = /；混淆内容常规提取拿不到（转义+eval 包裹）
	src := `eval("fetch('\x2fapi\x2fv3\x2fsecret-endpoint')")`
	reqs := FromJS(src, Options{Deobf: DeobfLight})
	if len(reqs) == 0 {
		t.Fatal("反混淆后未提取到结果")
	}
	found := false
	for _, r := range reqs {
		if strings.Contains(r.Raw, "/api/v3/secret-endpoint") {
			found = true
		}
	}
	if !found {
		t.Errorf("结果缺 /api/v3/secret-endpoint：%v", reqs)
	}
}

// TestFromJSDeobfOff 验证关闭 Deobfuscate 时保持旧行为（提取不到）。
func TestFromJSDeobfOff(t *testing.T) {
	src := `eval("fetch('\x2fapi\x2fv3\x2fsecret-endpoint')")`
	reqs := FromJS(src, Options{})
	for _, r := range reqs {
		if strings.Contains(r.Raw, "secret-endpoint") {
			t.Errorf("未开启反混淆不应提取到：%q", r.Raw)
		}
	}
}

// TestFromJSDeobfNormalUnaffected 验证正常代码反混淆不改变提取结果。
func TestFromJSDeobfNormalUnaffected(t *testing.T) {
	src := `fetch('/api/users');fetch('/api/orders/list');`
	base := FromJS(src, Options{})
	with := FromJS(src, Options{Deobf: DeobfLight})
	if len(base) != len(with) {
		t.Errorf("正常代码结果数变化：%d -> %d", len(base), len(with))
	}
}
