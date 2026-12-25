package parse

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsext"
)

// JS endpoint 提取：这是「不依赖浏览器」方案里最关键也最容易做脏的一环。
//
// 做法是从脚本源码里用保守正则捞三类东西：
//  1. 完整绝对 URL（https://...）
//  2. 带引号的绝对路径（"/api/user/list"），前后端分离项目的主要来源
//  3. 带引号的相对路径（"./api/x"、"../v2/x"）
//
// 刻意不做的事：不解析 AST、不拼接字符串、不处理 \x2f 这类转义。
// 原因是收益递减：真正值钱的接口路径基本都以完整字面量出现，
// AST extraction is supplied separately through the configured Goja adapter.
var (
	// 绝对 URL。排除尾部的引号与空白，避免把 JSON 标点吃进来。
	jsAbsURLRe = regexp.MustCompile(`https?://[A-Za-z0-9\-._~:/?#@!$&*+,;=%]+`)

	// 引号包裹的绝对路径，可带 query。\x60 是反引号，用于兼容模板字符串。
	jsQuotedPathRe = regexp.MustCompile("[\"'\x60](/[A-Za-z0-9_\\-./~%]*(?:\\?[A-Za-z0-9_\\-=&%.]*)?)[\"'\x60]")
	jsViteFSPathRe = regexp.MustCompile("[\"'\x60](/@fs/[A-Za-z]:/[^\"'\x60\\s?#]+\\.(?i:js|mjs|cjs)(?:\\?[^\"'\x60\\s#]*)?)[\"'\x60]")

	// 引号包裹的相对路径（以 ./ 或 ../ 开头）。
	jsRelPathRe = regexp.MustCompile("[\"'\x60](\\.{1,2}/[A-Za-z0-9_\\-./~%]+)[\"'\x60]")

	// 不带前导斜杠的多段路径，如 "api/v1/users"。限制至少两段，
	// 否则 "text/html"、"utf-8" 这类 MIME 与编码串会造成大量误报。
	jsMultiSegPathRe = regexp.MustCompile("[\"'\x60]([A-Za-z0-9_\\-]+(?:/[A-Za-z0-9_\\-]+){1,8}(?:\\?[A-Za-z0-9_\\-=&%.]*)?)[\"'\x60]")

	jsMediaHeaderRe = regexp.MustCompile(`(?i)(?:["'](?:content-type|accept)["']|\b(?:contentType|accept|formEncType))\s*(?::|===?|!==?)\s*["']([^"']+)["']`)

	// JS/CSS sourceMappingURL 注释，能直接暴露前端源码与构建结构。
	jsSourceMapRe = regexp.MustCompile(`(?m)[#@]\s*sourceMappingURL=([^\s*]+)`)
)

// jsNoiseRe 过滤明显不是接口路径的字符串。
var jsNoiseRe = regexp.MustCompile(`(?i)^(/|//|/\*|\*/)$|[%$]\{|\$\{|%s|%d|\{\{`)

// FromJS 从脚本或样式内容中提取 URL 候选。
//
// 若注入了 JSExtract（AST 引擎）且解析成功，直接用它的结果，**不叠加正则**：
// AST 已经把 `BASE + "/orders"` 合并成 `/v2/orders`，再叠正则会把 `"/v2"`、
// `"/orders"` 这些片段重新拆出来。2026-11-07 的 A/B 实测中，叠加后
// 探针 4 条已知噪音全部反弹（goja 档还丢了一条真实 URL），故保持不叠加。
// 只有 AST 明确解析失败（ESM 等）时才回退正则。
func FromJS(content string, o Options) []Request {
	content = prepareJS(content, o)
	if o.JSMode == JSModeAST && o.JSExtract != nil {
		if reqs, ok := o.JSExtract(content); ok {
			return withViteFSPathAliases(reqs)
		}
	}
	return withViteFSPathAliases(fromJSRegex(content))
}

// prepareJS applies transformations shared by JavaScript extraction entry
// points. Keep preprocessing before deobfuscation so callers can normalize or
// inject source before the bounded static recovery pass.
func prepareJS(content string, o Options) string {
	if o.JSPreprocess != nil {
		content = o.JSPreprocess(content)
	}
	if o.Deobf == DeobfLight {
		if t, changed := Recover(content); changed {
			content = t
		}
	}
	return content
}

// FromCSS 从样式表内容中提取 url(...)。
//
// CSS 必须单独处理：把 `.css` 送进 JS 解析器必然失败，回退正则后又只能捞到
// 带引号的字符串，真正的 url() 因为落在静态资源过滤里全部丢弃。
func FromCSS(content string) []Request {
	var out []Request
	seen := make(map[string]struct{}, 16)
	for _, m := range cssURLRe.FindAllStringSubmatch(content, -1) {
		raw := strings.TrimSpace(m[1])
		if !cssRefUsable(raw) {
			continue
		}
		if _, dup := seen[raw]; dup {
			continue
		}
		seen[raw] = struct{}{}
		out = append(out, Request{Raw: raw, Method: http.MethodGet, Source: "css"})
	}
	return out
}

// sourceMapURLReferences extracts sourceMappingURL declarations from either JS
// or CSS text. Parsing the referenced .map document remains a separate step.
func sourceMapURLReferences(content string) []Request {
	var out []Request
	seen := make(map[string]struct{})
	for _, m := range jsSourceMapRe.FindAllStringSubmatch(content, -1) {
		raw := strings.TrimSpace(m[1])
		if !jsext.IsUsableSourceMapReference(raw) || jsNoiseRe.MatchString(raw) || strings.ContainsAny(raw, "${}") {
			continue
		}
		if _, dup := seen[raw]; dup {
			continue
		}
		seen[raw] = struct{}{}
		out = append(out, Request{Raw: raw, Method: http.MethodGet, Source: "sourcemap"})
	}
	return out
}

// fromJSRegex 是零依赖的正则实现，作为 AST 引擎未启用或解析失败时的兜底。
func fromJSRegex(content string) []Request {
	if content == "" {
		return nil
	}

	var out []Request
	seen := make(map[string]struct{}, 64)

	push := func(raw, source string) {
		raw = strings.TrimSpace(raw)
		if raw == "" || len(raw) > 2048 {
			return
		}
		if jsNoiseRe.MatchString(raw) {
			return
		}
		// 模板占位符处理不了，跳过以免产生无法抓取的假路径
		if strings.ContainsAny(raw, "${}") {
			return
		}
		// JS 里的静态图片/字体路径数量巨大且价值低，直接丢弃；
		// 它们若真被页面引用，会从 HTML 那边正常发现。
		if base.IsStaticAsset(raw) {
			return
		}
		// 只剩根路径的无意义结果
		if raw == "/" {
			return
		}
		if _, dup := seen[raw]; dup {
			return
		}
		seen[raw] = struct{}{}
		out = append(out, Request{Raw: raw, Method: http.MethodGet, Source: source})
	}

	for _, m := range jsAbsURLRe.FindAllString(content, -1) {
		push(m, "js")
	}
	for _, m := range jsViteFSPathRe.FindAllStringSubmatch(content, -1) {
		push(m[1], "js")
	}
	for _, m := range jsQuotedPathRe.FindAllStringSubmatch(content, -1) {
		push(m[1], "js")
	}
	for _, m := range jsRelPathRe.FindAllStringSubmatch(content, -1) {
		push(m[1], "js")
	}
	mediaHeaders := jsMediaHeaderRe.FindAllStringSubmatchIndex(content, -1)
	for _, match := range jsMultiSegPathRe.FindAllStringSubmatchIndex(content, -1) {
		// Header values are media types, even when shaped like relative paths.
		// Restrict exclusion to the observed header value, preserving identical
		// strings used elsewhere as actual relative request targets.
		headerValue := false
		for _, header := range mediaHeaders {
			if match[2] >= header[2] && match[3] <= header[3] {
				headerValue = true
				break
			}
		}
		if !headerValue {
			push(content[match[2]:match[3]], "js")
		}
	}
	for _, req := range sourceMapURLReferences(content) {
		push(req.Raw, req.Source)
	}

	return out
}
