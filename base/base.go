// Package base contains shared types for parsing and crawling.

// It owns the request, parameter-value, and parser-limit models used by
// pkg/parse and the crawler orchestration layer.

package base

import "net/http"

// KindUnresolvedQuery preserves query-field evidence without guessing values.
const KindUnresolvedQuery = "unresolved-query"

// KindDocumentOrigin binds a root-relative constructor target to its page origin.
const KindDocumentOrigin = "document-origin-request"

// KindUnresolvedOrigin retains a constructor target whose base is unproven.
const KindUnresolvedOrigin = "unresolved-origin"

// Request 是一个提取到的 URL 候选。Raw 可能是相对路径，需调用方结合上下文解析。
type Request struct {
	Raw       string
	Method    string
	Source    string // 来源分类：标签名 / header:xxx / js / style 等
	Attribute string
	Tag       string
	// Evidence describes the semantic context that produced this candidate
	// (for example, a request call or a standalone literal).
	Evidence string
	// Conditional means a surrounding execution branch has not been resolved.
	Conditional bool
	// Confidence 为空表示地址可确定；"template" 表示含 EXPR 占位符，不可直接访问。
	Confidence string
	// Kind 标记语义类别，例如 "chunk"（打包产物分片）、"route"（前端路由）与 "icon"（页面图标）。
	// 为空表示普通提取结果。
	Kind string
	// Params 是从上下文推断出的参数名（表单控件、JS 调用参数对象）。
	// 只有名字没有取值——取不到真实值，编造一个反而会污染结果。
	Params []string
	// JSONBodyParams are keys of an explicit JSON object passed to an HTTP call.
	JSONBodyParams []string
	// ParamValues 是「值可静态确定」的那部分参数：hidden 的默认值、
	// select/radio/checkbox 的候选集合。只报告候选，不合成 URL。
	ParamValues []ParamValue
	// DefaultQuery serializes the successful controls of a GET form before
	// testfill. Nil means defaults could not be represented completely.
	DefaultQuery *string
	// Headers belong to the discovered request, not to global crawler options.
	Headers map[string]string
	// RequestBody is a bounded text payload observed during actual execution.
	RequestBody *string
	// StaticRequestBody is a bounded, normalized JSON contract from literal source.
	// It is not an observed payload and does not authorize replay.
	StaticRequestBody *string
}

// NewRequest 是 Request 的语法糖：多数解析器只填 Raw / Method / Source 三件套。
func NewRequest(raw, source string) Request {
	return Request{Raw: raw, Method: http.MethodGet, Source: source}
}

// ParamValue 是「值可静态确定」的表单参数：名字 + 候选取值 + 取值来源。
type ParamValue struct {
	// Name 参数名。
	Name string `json:"name"`
	// Values 候选取值，按 HTML 中出现顺序、已去重。
	Values []string `json:"values"`
	// Kind 取值来源：hidden / select / radio / checkbox /
	// input:<type>（文本类控件，P-2 新增，无静态候选时 Values 为空）。
	Kind string `json:"kind,omitempty"`
	// Type 是 input 控件的 type 属性归一化值（P-2 新增：
	// text/email/password/number/date/tel/url/search 等）。
	// testfill 按它选值形态；静态候选来源（hidden/select 等）留空。
	Type string `json:"type,omitempty"`
}
