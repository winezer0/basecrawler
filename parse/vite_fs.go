package parse

import (
	"encoding/json"
	"net/url"
	"path"
	"strings"

	"github.com/winezer0/basecrawler/base"
)

const viteFSPathPrefix = "/@fs/"

// withViteFSPathAliases adds the ordinary Windows-root URL corresponding to a
// Vite filesystem module URL. It preserves the original candidate because Vite
// may serve either spelling depending on its root and filesystem configuration.
func withViteFSPathAliases(requests []Request) []Request {
	if len(requests) == 0 {
		return requests
	}

	out := append([]Request(nil), requests...)
	seen := make(map[string]struct{}, len(requests)*2)
	for _, request := range requests {
		seen[viteAliasKey(request)] = struct{}{}
	}
	for _, request := range requests {
		if !viteFSResourceCandidate(request) {
			continue
		}
		aliasURL, removedVersion, ok := viteWindowsFSResourceAlias(request.Raw)
		if !ok {
			continue
		}
		alias := request
		alias.Raw = aliasURL
		alias.Source = "vite-fs-alias"
		alias.Evidence = "vite-fs-path-alias"
		alias.Kind = "chunk"
		if removedVersion {
			alias.Params = withoutParam(alias.Params, "v")
			alias.ParamValues = withoutParamValues(alias.ParamValues, "v")
		}
		key := viteAliasKey(alias)
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, alias)
	}
	return out
}

func viteAliasKey(request Request) string {
	method := strings.ToUpper(strings.TrimSpace(request.Method))
	identity, _ := json.Marshal([]any{
		method, request.Raw, request.Source, request.Evidence, request.Tag, request.Attribute,
		request.Confidence, request.Conditional, request.Kind, request.Params, request.JSONBodyParams,
		request.ParamValues, request.Headers, request.DefaultQuery, request.RequestBody,
	})
	return string(identity)
}

func viteFSResourceCandidate(request Request) bool {
	return request.Kind == "chunk" || request.Kind == "resource" || request.Source == "script" || request.Source == "js" ||
		request.Source == "sourcemap" || strings.HasPrefix(request.Source, "js-ast:") || strings.HasPrefix(request.Source, "chunk:")
}

func viteWindowsFSResourceAlias(raw string) (string, bool, bool) {
	u, err := url.Parse(raw)
	if err != nil || !strings.HasPrefix(u.Path, viteFSPathPrefix) {
		return "", false, false
	}

	filesystemPath := strings.TrimPrefix(u.Path, viteFSPathPrefix)
	if len(filesystemPath) < 4 || !isASCIIAlpha(filesystemPath[0]) || filesystemPath[1:3] != ":/" {
		return "", false, false
	}
	aliasPath := filesystemPath[2:]
	ext := strings.ToLower(path.Ext(aliasPath))
	if ext != ".js" && ext != ".mjs" && ext != ".cjs" {
		return "", false, false
	}

	alias := *u
	alias.Path = aliasPath
	alias.RawPath = ""
	var removedVersion bool
	alias.RawQuery, removedVersion = withoutViteVersion(u.RawQuery)
	if alias.RawQuery == "" {
		alias.ForceQuery = false
	}
	return alias.String(), removedVersion, true
}

func withoutViteVersion(rawQuery string) (string, bool) {
	if rawQuery == "" {
		return rawQuery, false
	}
	parts := strings.Split(rawQuery, "&")
	kept := make([]string, 0, len(parts))
	removed := false
	for _, part := range parts {
		key := part
		if i := strings.IndexByte(key, '='); i >= 0 {
			key = key[:i]
		}
		decoded, err := url.QueryUnescape(key)
		if err != nil {
			return rawQuery, false
		}
		if decoded == "v" {
			removed = true
			continue
		}
		kept = append(kept, part)
	}
	return strings.Join(kept, "&"), removed
}

func withoutParam(params []string, name string) []string {
	if len(params) == 0 {
		return params
	}
	out := make([]string, 0, len(params))
	for _, param := range params {
		if param != name {
			out = append(out, param)
		}
	}
	return out
}

func withoutParamValues(values []base.ParamValue, name string) []base.ParamValue {
	if len(values) == 0 {
		return values
	}
	out := make([]base.ParamValue, 0, len(values))
	for _, value := range values {
		if value.Name != name {
			out = append(out, value)
		}
	}
	return out
}

func isASCIIAlpha(value byte) bool {
	return value >= 'A' && value <= 'Z' || value >= 'a' && value <= 'z'
}
