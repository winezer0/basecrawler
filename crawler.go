package basecrawler

import (
	"context"
	"errors"
	"regexp"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/frontier"
	engine "github.com/winezer0/basecrawler/internal/crawler"
	"github.com/winezer0/basecrawler/internal/fuzzdict"
)

// Crawler owns one crawl run. Create it with New and close it when finished.
type Crawler struct {
	engine *engine.Crawler
}

// DefaultOptions returns production-oriented crawler defaults.
func DefaultOptions() *Options {
	defaults := engine.DefaultOptions()
	return &Options{
		MaxDepth:                defaults.MaxDepth,
		MaxResourceDepth:        defaults.MaxResourceDepth,
		Strategy:                defaults.Strategy,
		MaxURLs:                 defaults.MaxURLs,
		Concurrency:             defaults.Concurrency,
		PerHostConcurrency:      defaults.PerHostConcurrency,
		RateLimit:               defaults.RateLimit,
		MaxSeen:                 defaults.MaxSeen,
		MaxPagesPerHost:         defaults.MaxPagesPerHost,
		StableHostQuota:         defaults.StableHostQuota,
		Scope:                   defaults.Scope,
		ScopeRegex:              defaults.ScopeRegex,
		InsidePath:              defaults.InsidePath,
		IncludeRegex:            append([]*regexp.Regexp(nil), defaults.IncludeRegex...),
		ExcludeRegex:            append([]*regexp.Regexp(nil), defaults.ExcludeRegex...),
		FollowRobots:            defaults.FollowRobots,
		FollowRobotsDisallow:    defaults.FollowRobotsDisallow,
		FollowSitemap:           defaults.FollowSitemap,
		FollowLLMS:              defaults.FollowLLMS,
		FollowFormActions:       defaults.FollowFormActions,
		ProbeConditionalGET:     defaults.ProbeConditionalGET,
		MaxConditionalGETProbes: defaults.MaxConditionalGETProbes,
		RouteExpand:             defaults.RouteExpand,
		MaxRouteExpand:          defaults.MaxRouteExpand,
		FuzzPaths:               defaults.FuzzPaths,
		FuzzDict:                append([]string(nil), defaults.FuzzDict...),
		Timeout:                 defaults.Timeout,
		MaxBodySize:             defaults.MaxBodySize,
		Insecure:                defaults.Insecure,
		Proxy:                   defaults.Proxy,
		UserAgent:               defaults.UserAgent,
		Headers:                 defaults.Headers.Clone(),
		Retries:                 defaults.Retries,
		MaxRedirects:            defaults.MaxRedirects,
		NoRedirects:             defaults.NoRedirects,
		ExtractJS:               defaults.ExtractJS,
		JSEngine:                JSEngine(defaults.JSEngine),
		ExtractFromStyle:        defaults.ExtractFromStyle,
		ExtractJSON:             defaults.ExtractJSON,
		ExtractChunkGraph:       defaults.ExtractChunkGraph,
		RouteExec:               defaults.RouteExec,
		MediaEnvironment:        defaults.MediaEnvironment,
		RouteExecWindow:         defaults.RouteExecWindow,
		RouteExecMaxWindow:      defaults.RouteExecMaxWindow,
		CSPHints:                defaults.CSPHints,
		NoiseFilter:             defaults.NoiseFilter,
		Deobfuscate:             defaults.Deobfuscate,
		DeobfForce:              defaults.DeobfForce,
		DeobfExec:               defaults.DeobfExec,
		ExtractCurlBlocks:       defaults.ExtractCurlBlocks,
		ProbeOpenAPI:            defaults.ProbeOpenAPI,
		AllowUnsafeSend:         defaults.AllowUnsafeSend,
	}
}

// New constructs a crawler. A nil options value uses DefaultOptions.
func New(options *Options) (*Crawler, error) {
	if options == nil {
		options = DefaultOptions()
	}
	instance, err := engine.New(toEngineOptions(options))
	if err != nil {
		return nil, err
	}
	return &Crawler{engine: instance}, nil
}

// Crawl collects pages and assets reachable from the seed URLs.
func (c *Crawler) Crawl(ctx context.Context, seeds ...string) ([]Result, error) {
	if c == nil || c.engine == nil {
		return nil, errors.New("crawler is not initialized")
	}
	results, err := c.engine.Crawl(ctx, seeds...)
	if results == nil {
		return nil, err
	}
	out := make([]Result, len(results))
	for i, result := range results {
		out[i] = resultFromEngine(result)
	}
	return out, err
}

// InScope reports whether rawURL is inside the configured crawl scope.
func (c *Crawler) InScope(rawURL string) bool {
	return c != nil && c.engine != nil && c.engine.InScope(rawURL)
}

// Limits returns resource-limit events observed during this crawl.
func (c *Crawler) Limits() []base.LimitEvent {
	if c == nil || c.engine == nil {
		return nil
	}
	return c.engine.Limits()
}

type Completion = engine.Completion
type CompletionReason = engine.CompletionReason

func (c *Crawler) Completion() Completion {
	if c == nil || c.engine == nil {
		return Completion{Status: "not_started", Reasons: []CompletionReason{}}
	}
	return c.engine.Completion()
}

// Close releases crawler resources.
func (c *Crawler) Close() error {
	if c == nil || c.engine == nil {
		return nil
	}
	return c.engine.Close()
}

func toEngineOptions(options *Options) *engine.Options {
	var onDiscovery func(engine.Result)
	if options.OnDiscovery != nil || options.OnDiscoveryEvent != nil {
		onDiscovery = func(result engine.Result) {
			if options.OnDiscovery != nil {
				options.OnDiscovery(resultFromEngine(result))
			}
			if options.OnDiscoveryEvent != nil {
				options.OnDiscoveryEvent(discoveryFromResult(resultFromEngine(result)))
			}
		}
	}
	var onResult func(engine.Result)
	if callback := options.OnResult; callback != nil {
		onResult = func(result engine.Result) {
			callback(resultFromEngine(result))
		}
	}

	return &engine.Options{
		MaxDepth:                options.MaxDepth,
		MaxResourceDepth:        options.MaxResourceDepth,
		Strategy:                options.Strategy,
		MaxURLs:                 options.MaxURLs,
		Concurrency:             options.Concurrency,
		PerHostConcurrency:      options.PerHostConcurrency,
		RateLimit:               options.RateLimit,
		Timeout:                 options.Timeout,
		MaxBodySize:             options.MaxBodySize,
		Scope:                   frontier.Scope(options.Scope),
		ScopeRegex:              options.ScopeRegex,
		FollowRobots:            options.FollowRobots,
		FollowRobotsDisallow:    options.FollowRobotsDisallow,
		FollowFormActions:       options.FollowFormActions,
		ProbeConditionalGET:     options.ProbeConditionalGET,
		MaxConditionalGETProbes: options.MaxConditionalGETProbes,
		AllowUnsafeSend:         options.AllowUnsafeSend,
		FollowSitemap:           options.FollowSitemap,
		FollowLLMS:              options.FollowLLMS,
		ExtractJS:               options.ExtractJS,
		JSEngine:                engine.JSEngine(options.JSEngine),
		ExtractFromStyle:        options.ExtractFromStyle,
		ExtractJSON:             options.ExtractJSON,
		ExtractChunkGraph:       options.ExtractChunkGraph,
		RouteExec:               options.RouteExec,
		MediaEnvironment:        options.MediaEnvironment,
		RouteExecWindow:         options.RouteExecWindow,
		RouteExecMaxWindow:      options.RouteExecMaxWindow,
		RouteExpand:             options.RouteExpand,
		MaxRouteExpand:          options.MaxRouteExpand,
		CSPHints:                options.CSPHints,
		StableHostQuota:         options.StableHostQuota,
		NoiseFilter:             options.NoiseFilter,
		Deobfuscate:             options.Deobfuscate,
		DeobfForce:              options.DeobfForce,
		DeobfExec:               options.DeobfExec,
		ExtractCurlBlocks:       options.ExtractCurlBlocks,
		ProbeOpenAPI:            options.ProbeOpenAPI,
		FuzzPaths:               options.FuzzPaths,
		FuzzDict:                append([]string(nil), options.FuzzDict...),
		MaxSeen:                 options.MaxSeen,
		MaxPagesPerHost:         options.MaxPagesPerHost,
		Insecure:                options.Insecure,
		Proxy:                   options.Proxy,
		UserAgent:               options.UserAgent,
		Headers:                 options.Headers.Clone(),
		Retries:                 options.Retries,
		NoRedirects:             options.NoRedirects,
		MaxRedirects:            options.MaxRedirects,
		InsidePath:              options.InsidePath,
		ExcludeRegex:            append([]*regexp.Regexp(nil), options.ExcludeRegex...),
		IncludeRegex:            append([]*regexp.Regexp(nil), options.IncludeRegex...),
		OnResult:                onResult,
		OnDiscovery:             onDiscovery,
		OnError:                 options.OnError,
	}
}

func discoveryFromResult(result Result) Discovery {
	discovery := Discovery{
		URL:            result.URL,
		Method:         result.Method,
		Params:         append([]string(nil), result.Params...),
		JSONBodyParams: append([]string(nil), result.JSONBodyParams...),
		Source:         result.Source,
		Attribute:      result.Attribute,
		Tag:            result.Tag,
		Depth:          result.Depth,
		Referer:        result.Referer,
		Confidence:     result.Confidence,
		Kind:           result.Kind,
		Evidence:       result.Evidence,
		Conditional:    result.Conditional,
	}
	discovery.Headers, discovery.RequestBody, discovery.ParamValues = snapshotRequestPayload(result.Headers, result.RequestBody, result.ParamValues)
	discovery.StaticRequestBody = snapshotBody(result.StaticRequestBody)
	return discovery
}

func resultFromEngine(result engine.Result) Result {
	out := Result{
		URL:             result.URL,
		Method:          result.Method,
		Source:          result.Source,
		Attribute:       result.Attribute,
		Tag:             result.Tag,
		Depth:           result.Depth,
		StatusCode:      result.StatusCode,
		Error:           result.Error,
		ContentType:     result.ContentType,
		Referer:         result.Referer,
		Confidence:      result.Confidence,
		Kind:            result.Kind,
		Evidence:        result.Evidence,
		Conditional:     result.Conditional,
		Params:          append([]string(nil), result.Params...),
		JSONBodyParams:  append([]string(nil), result.JSONBodyParams...),
		Raw:             result.Raw,
		APIBaseURL:      result.APIBaseURL,
		APIBaseEvidence: result.APIBaseEvidence,
		OriginalURL:     result.OriginalURL,
	}
	out.Headers, out.RequestBody, out.ParamValues = snapshotRequestPayload(result.Headers, result.RequestBody, result.ParamValues)
	out.StaticRequestBody = snapshotBody(result.StaticRequestBody)
	return out
}

// ParseFuzzDict parses newline-separated paths for fuzz discovery.
func ParseFuzzDict(content string) []string {
	return fuzzdict.ParseFuzzDict(content)
}

// BuiltinFuzzDict returns the built-in discovery path list.
func BuiltinFuzzDict() []string {
	return fuzzdict.BuiltinFuzzDict()
}

// AppendFuzzDict combines path lists and removes duplicates.
func AppendFuzzDict(basePaths, extra []string) []string {
	return fuzzdict.AppendFuzzDict(basePaths, extra)
}
