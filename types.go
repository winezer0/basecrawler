package basecrawler

import (
	"net/http"
	"regexp"
	"time"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/frontier"
)

// Scope limits which URLs a crawler may add to its frontier.
type Scope = frontier.Scope

// MediaEnvironment supplies virtual media inputs without a browser or display.
type MediaEnvironment = base.MediaEnvironment

// DefaultMediaEnvironment returns an independent default execution context.
func DefaultMediaEnvironment() MediaEnvironment { return base.DefaultMediaEnvironment() }

const (
	ScopeSameHost  = frontier.SameHost
	ScopeSubdomain = frontier.Subdomain
	ScopeAny       = frontier.Any
	ScopeDN        = frontier.DN
	ScopeRegex     = frontier.URLRegex
)

// JSEngine selects the JavaScript endpoint extraction engine.
type JSEngine string

const (
	JSEngineRegex JSEngine = "regex"
	JSEngineAuto  JSEngine = "auto"
	JSEngineGoja  JSEngine = "goja"
)

const (
	KindCSPSource = "csp-source"
	KindCSPReport = "csp-report"
)

// Result describes a crawl result, which may be a fetched response or an unfetched clue.
type Result struct {
	URL         string            `json:"url"`
	Method      string            `json:"method,omitempty"`
	Source      string            `json:"source,omitempty"`
	Attribute   string            `json:"attribute,omitempty"`
	Tag         string            `json:"tag,omitempty"`
	Depth       int               `json:"depth"`
	StatusCode  int               `json:"status,omitempty"`
	Error       string            `json:"error,omitempty"`
	ContentType string            `json:"content_type,omitempty"`
	Referer     string            `json:"referer,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	// RequestBody preserves an actual executed text payload; nil means unknown.
	RequestBody *string `json:"request_body,omitempty"`
	// StaticRequestBody is a normalized source contract, not an observed payload.
	StaticRequestBody *string `json:"static_request_body,omitempty"`

	// Confidence is empty for a directly testable URL; template/interface/clue
	// identify route shapes, non-GET endpoints, and informational hints.
	Confidence string `json:"confidence,omitempty"`
	// Kind marks special values such as bundle chunks, routes, declared icons, or curl examples.
	Kind string `json:"kind,omitempty"`
	// Evidence records whether an item came from a request sink or a path-shaped string.
	Evidence string `json:"evidence,omitempty"`
	// Conditional marks a static target waiting for its execution context.
	Conditional bool `json:"conditional,omitempty"`
	// Params contains parameter names inferred from the surrounding context.
	Params         []string `json:"params,omitempty"`
	JSONBodyParams []string `json:"json_body_params,omitempty"`
	// ParamValues contains statically known form values; these are not appended
	// to the URL because hidden values commonly contain session or CSRF tokens.
	ParamValues []base.ParamValue `json:"param_values,omitempty"`
	// Raw contains the original command for Kind=curl results.
	Raw string `json:"raw,omitempty"`
	// RequestSource preserves the discovery source when Source is "testfill".
	RequestSource   string `json:"request_source,omitempty"`
	APIBaseURL      string `json:"api_base_url,omitempty"`
	APIBaseEvidence string `json:"api_base_evidence,omitempty"`
	OriginalURL     string `json:"original_url,omitempty"`
}

// Discovery describes one source edge before request scheduling and deduplication.
// It carries the request contract and provenance without HTTP response status.
type Discovery struct {
	URL               string            `json:"url"`
	Method            string            `json:"method,omitempty"`
	Params            []string          `json:"params,omitempty"`
	JSONBodyParams    []string          `json:"json_body_params,omitempty"`
	ParamValues       []base.ParamValue `json:"param_values,omitempty"`
	Headers           map[string]string `json:"headers,omitempty"`
	RequestBody       *string           `json:"request_body,omitempty"`
	StaticRequestBody *string           `json:"static_request_body,omitempty"`
	Source            string            `json:"source,omitempty"`
	Attribute         string            `json:"attribute,omitempty"`
	Tag               string            `json:"tag,omitempty"`
	Depth             int               `json:"depth"`
	Referer           string            `json:"referer,omitempty"`
	Confidence        string            `json:"confidence,omitempty"`
	Kind              string            `json:"kind,omitempty"`
	Evidence          string            `json:"evidence,omitempty"`
	Conditional       bool              `json:"conditional,omitempty"`
}

// Options is the public configuration for one crawler instance.
// Start with DefaultOptions and override the fields needed by the application.
type Options struct {
	// Crawl limits and scheduling.
	MaxDepth           int    // Maximum link depth; seeds are depth 0 and 0 means unlimited.
	MaxResourceDepth   int    // Consecutive resource dependency depth; 0 keeps legacy link-depth counting.
	Strategy           string // breadth-first (default) or depth-first; depth-first visits serially.
	MaxURLs            int    // Maximum number of fetched URLs; 0 means unlimited.
	Concurrency        int    // Global concurrent fetch limit.
	PerHostConcurrency int    // Per-host concurrent fetch limit.
	RateLimit          int    // Global requests per second; 0 disables rate limiting.
	MaxSeen            int    // Maximum number of distinct URLs; 0 means unlimited.
	MaxPagesPerHost    int    // Maximum successful HTML pages per host; 0 means unlimited.
	StableHostQuota    bool   // Use deterministic per-host task ordering.

	// URL scope and crawl policy.
	Scope                   Scope            // URL scope, such as ScopeSameHost or ScopeSubdomain.
	ScopeRegex              *regexp.Regexp   // Full-URL scope rule; used when Scope is ScopeRegex.
	InsidePath              bool             // Restrict crawling to the seed URL path and descendants.
	IncludeRegex            []*regexp.Regexp // If non-empty, keep only URLs matching one of these.
	ExcludeRegex            []*regexp.Regexp // Drop URLs matching one of these.
	FollowRobots            bool             // Fetch and parse robots.txt.
	FollowRobotsDisallow    bool             // Fetch paths listed by robots.txt Disallow rules.
	FollowSitemap           bool             // Fetch and recursively parse sitemap files.
	FollowLLMS              bool             // Fetch official llms.txt indexes and collect documentation routes.
	FollowFormActions       bool             // Fetch non-GET form action URLs using GET semantics.
	ProbeConditionalGET     bool             // Probe complete conditional request-call GETs; enabled by DefaultOptions.
	MaxConditionalGETProbes int              // Maximum unique probe URLs admitted per crawl; default 2, positive when enabled.
	RouteExpand             bool             // Probe concrete paths derived from frontend route templates.
	MaxRouteExpand          int              // Maximum route templates expanded per crawl.
	FuzzPaths               bool             // Probe the built-in path dictionary for each origin.
	FuzzDict                []string         // Custom fuzz paths; replaces the built-in list when non-empty.

	// HTTP transport.
	Timeout      time.Duration // Per-request timeout.
	MaxBodySize  int64         // Maximum response body bytes read per request.
	Insecure     bool          // Skip TLS certificate verification.
	Proxy        string        // HTTP or SOCKS5 proxy URL; empty connects directly.
	UserAgent    string        // Custom User-Agent; empty uses the default.
	Headers      http.Header   // Additional headers attached to each request.
	Retries      int           // Retry count for transport errors and 5xx responses.
	MaxRedirects int           // Maximum redirect hops followed.
	NoRedirects  bool          // Return the first 3xx response without following it.

	// Response and source extraction.
	ExtractJS         bool     // Extract endpoints from JavaScript, CSS, and inline scripts.
	JSEngine          JSEngine // JavaScript parser selection; defaults to JSEngineAuto.
	ExtractFromStyle  bool     // Extract CSS URLs from style attributes and blocks.
	ExtractJSON       bool     // Extract candidate URLs from JSON responses.
	ExtractChunkGraph bool     // Recover lazy chunks and route tables from bundles.
	RouteExec         bool     // Execute matching bundles as a route recovery fallback.
	// MediaEnvironment overrides the deterministic virtual media context; nil uses defaults.
	// RouteExecWindow defaults to 30s; RouteExecMaxWindow defaults to four times that window.
	RouteExecWindow    time.Duration
	RouteExecMaxWindow time.Duration
	MediaEnvironment   *base.MediaEnvironment
	CSPHints           bool // Report allowed origins and reporting endpoints from CSP headers.
	NoiseFilter        bool // Filter known noisy JavaScript candidates.
	Deobfuscate        bool // Apply lightweight static JavaScript deobfuscation.
	DeobfForce         bool // Attempt deobfuscation when signature detection misses.
	DeobfExec          bool // Run matching string-array decoders in the sandbox.
	ExtractCurlBlocks  bool // Extract curl examples from HTML code blocks.
	ProbeOpenAPI       bool // Probe standard OpenAPI and Swagger locations.

	// Request generation and callbacks.
	AllowUnsafeSend  bool                        // Allow generated non-idempotent test requests to be sent.
	OnDiscovery      func(Result)                // Serialized source-edge callback before navigation dedup; no request status.
	OnDiscoveryEvent func(Discovery)             // Typed source-edge callback; additive replacement for OnDiscovery.
	OnResult         func(Result)                // Serialized candidates (status 0), responses and failures; multiple evidence rows per URL.
	OnError          func(url string, err error) // Called when a crawl request fails.
}
