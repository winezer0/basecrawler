package parse

import (
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/winezer0/basecrawler/base"
)

// Next.js（App Router）把服务端组件树序列化成若干段 JSON，逐段塞进
// `<script>self.__next_f.push([1,"..."])</script>`。这些片段里同时带着
//
//   - chunk 路径：`/_next/static/chunks/x.js`，以及省略前缀的 `static/chunks/x.js`
//   - 页面路径：`/docs`、`/docs/15`、`/support-policy`
//   - 外链：`https://vercel.com/templates/...`
//
// 这是文件路由框架里**唯一结构化暴露导航结构**的地方——Next.js 的页面路径
// 来自构建时的目录扫描，运行时只剩这份 payload。所以它比"从路由表里找
// routes 数组"更可靠，值得单独解析。
//
// 设计上刻意不做 RSC 结构解析：payload 的语法随版本变化（`$L`、`$S` 等标记），
// 而我们要的只是"里面有哪些像地址的字符串"。逐片段取字符串字面量即可，
// 不需要跨片段拼接——单个片段内就已经是完整的路径值。

// nextFlightPatterns 匹配一段 RSC payload，捕获其中的字符串。
// 实测有两种常见写法，按表驱动逐个取，命中结果合并后统一去重：
//
//	self.__next_f.push([1,"..."])
//	(self.__next_f=self.__next_f||[]).push([1,"..."])
//
// 字符串里允许出现转义序列，所以用 `(?:[^"\\]|\\.)*` 而不是 `.*?`：
// 后者遇到 `\"` 会提前截断，半个 payload 被当成完整片段。
var nextFlightPatterns = []*regexp.Regexp{
	regexp.MustCompile(`self\.__next_f\.push\(\s*\[\s*1\s*,\s*"((?:[^"\\]|\\.)*)"`),
	regexp.MustCompile(`\(\s*self\.__next_f\s*=\s*self\.__next_f\s*\|\|\s*\[\]\s*\)\s*\.push\(\s*\[\s*1\s*,\s*"((?:[^"\\]|\\.)*)"`),
}

// flightStringRe 取 payload 里的字符串字面量。
var flightStringRe = regexp.MustCompile(`"((?:[^"\\]|\\.){2,200})"`)

// flightURLFieldRe prefers values assigned to navigation fields in serialized
// React data. The payload also contains route indexes and source filenames
// that look like paths but are not request URLs.
var flightURLFieldRe = regexp.MustCompile(`(?i)"(?:url|href)"\s*:\s*"((?:[^"\\]|\\.)*)"`)

var flightRecordStartRe = regexp.MustCompile(`^(?:[0-9a-fA-F]{1,16}:|:)`)

// maxFlightPaths 限制单页产出，避免超大 payload 把队列灌满。
const maxFlightPaths = 800

// LooksLikeNextFlight 判断一段内联脚本是否是 Next.js 的 RSC 流。
func LooksLikeNextFlight(script string) bool {
	return strings.Contains(script, "__next_f")
}

func hasNextFlightTransport(script string) bool {
	for _, pattern := range nextFlightPatterns {
		if pattern.MatchString(script) {
			return true
		}
	}
	return false
}

// FromNextFlight 从 Next.js 的 RSC 流式脚本里提取路径。
//
// 产出分两类：
//   - 构建产物（.js/.css/.woff 结尾）→ Kind=chunk，与 webpack/Vite 的 chunk 同义
//   - 其余路径 → 普通 URL（页面或接口），按正常流程抓取
func FromNextFlight(script string) []base.Request {
	return FromNextFlightWithLimits(script, nil)
}

// fromNextFlight 是带截断统计的内部实现；公共入口保持原有签名不变。
func FromNextFlightWithLimits(script string, r *base.LimitReport) []base.Request {
	type transportMatch struct {
		offset  int
		payload string
	}
	var matches []transportMatch
	for _, re := range nextFlightPatterns {
		for _, indexes := range re.FindAllStringSubmatchIndex(script, -1) {
			matches = append(matches, transportMatch{indexes[0], script[indexes[2]:indexes[3]]})
		}
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].offset < matches[j].offset })
	if len(matches) == 0 {
		return nil
	}

	var payloads []string
	for _, match := range matches {
		payload, ok := base.UnescapeJSString(match.payload)
		if ok {
			payloads = append(payloads, payload)
		}
	}

	// Join transport chunks before parsing: a JSON model may cross push calls.
	var structured []base.Request
	modelCount := 0
	visitFlightModels([]byte(strings.Join(payloads, "")), func(_ string, model []byte) {
		modelCount++
		structured = append(structured, fromFlightModelJSON(model)...)
	})
	var candidatesInput []base.Request
	if modelCount > 0 {
		explicit := false
		for _, request := range structured {
			explicit = explicit || request.Evidence == "explicit-url-field" || request.Evidence == "bound-route-parameters"
		}
		for _, request := range structured {
			if !explicit || request.Evidence != "" || chunkKindOf(request.Raw) != "" {
				candidatesInput = append(candidatesInput, request)
			}
		}
	} else if !flightRecordStartRe.MatchString(strings.Join(payloads, "")) {
		for _, raw := range nextFlightCandidateStrings(payloads) {
			candidatesInput = append(candidatesInput, base.Request{Raw: raw})
		}
	}
	var routes, chunks []base.Request
	seen := make(map[string]struct{}, 64)
	candidates := 0
	for _, input := range candidatesInput {
		p, kind, ok := nextFlightPath(input.Raw)
		if !ok {
			continue
		}
		// Preserve different evidence for the same URL: rendered text must not
		// hide a later href, and an href must not erase a metadata observation.
		key := p + "\x00" + input.Confidence + "\x00" + input.Evidence
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		candidates++
		request := input
		method := request.Method
		if method == "" {
			method = "GET"
		}
		request.Raw, request.Method, request.Source, request.Kind = p, method, "next-flight", kind
		if isFlightRouteTemplate(p) {
			request.Confidence = "clue"
			request.Evidence = "route-template-metadata"
		}
		if kind == "chunk" {
			if len(chunks) < maxFlightPaths {
				chunks = append(chunks, request)
			}
		} else if len(routes) < maxFlightPaths {
			routes = append(routes, request)
		}
	}
	// RSC payloads may list hundreds of build assets before their page routes.
	// Keep the shared output cap, but spend it on navigable routes first.
	out := make([]base.Request, 0, maxFlightPaths)
	out = append(out, routes...)
	chunkBudget := maxFlightPaths - len(out)
	if chunkBudget > len(chunks) {
		chunkBudget = len(chunks)
	}
	out = append(out, chunks[:chunkBudget]...)
	r.Record(base.NewLimitEvent(base.LimitNextFlight, candidates, len(out)))
	return out
}

func nextFlightCandidateStrings(payloads []string) []string {
	var explicit []string
	for _, payload := range payloads {
		for _, match := range flightURLFieldRe.FindAllStringSubmatch(payload, -1) {
			raw, ok := base.UnescapeJSString(match[1])
			if !ok {
				continue
			}
			if _, _, ok := nextFlightPath(raw); ok {
				explicit = append(explicit, raw)
			}
		}
	}
	if len(explicit) > 0 {
		return explicit
	}

	var fallback []string
	for _, payload := range payloads {
		for _, match := range flightStringRe.FindAllStringSubmatch(payload, -1) {
			raw, ok := base.UnescapeJSString(match[1])
			if ok {
				fallback = append(fallback, raw)
			}
		}
	}
	return fallback
}

// nextFlightPath 判断一个 payload 字符串是否是可用地址，并补全缺失的前缀。
//
// App Router 的 chunk 引用有两种写法，实测同一份 payload 里混着出现：
//
//	"/_next/static/chunks/a.js"   带前缀
//	"static/chunks/b.js"          省略了 /_next/
//
// 后者按 Next.js 的固定目录约定补回 `/_next/`；`/_next/` 是构建产物目录，
// 不受 basePath / assetPrefix 影响（那两个只加在它前面）。
func nextFlightPath(s string) (string, string, bool) {
	if s == "" || len(s) > 300 {
		return "", "", false
	}
	// 含空白的一律丢弃：payload 里的文案、RSC 标记都会混进来
	if strings.ContainsAny(s, " \t\r\n") {
		return "", "", false
	}

	switch {
	case strings.HasPrefix(s, "https://"), strings.HasPrefix(s, "http://"):
		u, err := url.Parse(s)
		if err != nil || u.Host == "" || u.User != nil {
			return "", "", false
		}
		return s, chunkKindOf(u.Path), true
	case strings.HasPrefix(s, "//"):
		// 协议相对：交给上层按当前页面的 scheme 解析
		return s, "", true
	case strings.HasPrefix(s, "/"):
		// 排除 RSC 标记与模板占位：`/$L123`、`/x/EXPR`
		if strings.HasPrefix(s, "/$") || strings.Contains(s, "EXPR") {
			return "", "", false
		}
		return s, chunkKindOf(s), true
	case strings.HasPrefix(s, "static/"):
		p := "/_next/" + s
		return p, chunkKindOf(p), true
	}
	return "", "", false
}

// chunkKindOf 判断是否指向构建产物。
func chunkKindOf(p string) string {
	for _, ext := range []string{
		".js", ".mjs", ".css",
		".woff", ".woff2", ".ttf", ".otf",
		".svg", ".png", ".jpg", ".jpeg", ".webp", ".avif", ".ico",
	} {
		if strings.HasSuffix(p, ext) {
			return "chunk"
		}
	}
	return ""
}
