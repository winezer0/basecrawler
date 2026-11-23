package parse

import (
	"net/http"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

var inlineScriptRelativeDirectoryRe = regexp.MustCompile("[\"'\\s](" + relativeDirectoryPathPattern + ")[\"'\\s]")

// fromInlineScript 统一分派内联 <script> 的内容。
//
// 分派顺序按「结构化程度」从高到低：专用载体解析 → 通用 JS 提取。
// 关键约定是**任何一层产出为空都要继续往下走**，不能整段丢弃：
// 例如只含 `self.__next_f=self.__next_f||[]` 的初始化脚本里，
// 既有 __next_f 标记，也可能同时写着普通的接口地址。
func fromInlineScript(n *html.Node, src string, o Options) []Request {
	var reqs []Request
	if kind, ok := InlineJSONKind(n); ok {
		// 结构化解析 + 原有 AST 提取**合并**，不是二选一。
		// 2026-11-07 的 800 配额 A/B 实测：只跑 FromInlineJSON 会丢掉旧版
		// 从同一份 payload 里拿到的 75 条真实 URL（外链脚本、logo 等）——
		// 它们要么排在 200 条上限之后，要么是被我们过滤的静态资源。
		// 两者语义不同：一个按 JSON 解码还原 \u002F，一个覆盖更宽的字段，
		// 合并后由 frontier 去重，不会互相抵消。
		reqs = FromInlineJSONWithLimits(src, kind, o.Limits)
		reqs = mergeInlineScriptRequests(reqs, filterInlineASTCandidates(FromJS(src, o)))
	} else if LooksLikeNextFlight(src) {
		reqs = FromNextFlightWithLimits(src, o.Limits)
		if len(reqs) == 0 {
			reqs = FromJS(src, o)
		}
	} else {
		reqs = FromJS(src, o)
	}
	return withInlineScriptRelativeDirectories(src, reqs)
}

func withInlineScriptRelativeDirectories(src string, reqs []Request) []Request {
	seen := make(map[string]struct{}, len(reqs))
	for i := range reqs {
		req := &reqs[i]
		method := strings.ToUpper(strings.TrimSpace(req.Method))
		if method == "" {
			method = "GET"
		}
		seen[method+"\x00"+req.Raw] = struct{}{}
		if !relativeDirectoryPathUsable(req.Raw) ||
			(req.Source != "js" && !strings.HasPrefix(req.Source, "js-ast:")) ||
			(req.Evidence != "" && req.Evidence != "literal") {
			continue
		}
		req.Source = "inline-script:relative"
		req.Evidence = "relative-endpoint"
		req.Confidence = ""
	}

	var relative []Request
	for _, match := range inlineScriptRelativeDirectoryRe.FindAllStringSubmatch(src, -1) {
		raw := match[1]
		if !relativeDirectoryPathUsable(raw) {
			continue
		}
		key := http.MethodGet + "\x00" + raw
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		relative = append(relative, Request{
			Raw: raw, Method: http.MethodGet,
			Source: "inline-script:relative", Evidence: "relative-endpoint",
		})
	}
	return mergeInlineScriptRequests(reqs, relative)
}

func filterInlineASTCandidates(reqs []Request) []Request {
	out := make([]Request, 0, len(reqs))
	for _, req := range reqs {
		if req.Evidence == "request-call" || req.Evidence == "module-load" {
			out = append(out, req)
			continue
		}
		if !inlineASTCandidateUsable(req.Raw) {
			continue
		}
		out = append(out, req)
	}
	return out
}

func mergeInlineScriptRequests(primary, supplemental []Request) []Request {
	seen := make(map[string]struct{}, len(primary)+len(supplemental))
	out := make([]Request, 0, len(primary)+len(supplemental))
	add := func(req Request) {
		method := strings.ToUpper(strings.TrimSpace(req.Method))
		if method == "" {
			method = "GET"
		}
		// Keep independent evidence: a textual clue must not hide a real link.
		key := method + "\x00" + req.Raw + "\x00" + req.Confidence
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, req)
	}
	for _, req := range primary {
		add(req)
	}
	for _, req := range supplemental {
		add(req)
	}
	return out
}
