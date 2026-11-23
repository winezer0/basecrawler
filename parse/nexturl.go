package parse

import (
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// ResolveNextURLObject binds only the query attached to this URL object. It
// never searches sibling records or enumerates combinations of parameter values.
func ResolveNextURLObject(object map[string]any) (string, bool) {
	pathname, ok := object["pathname"].(string)
	if !ok || !strings.HasPrefix(pathname, "/") || strings.HasPrefix(pathname, "//") {
		return "", false
	}
	u, err := url.Parse(pathname)
	if err != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	query, _ := object["query"].(map[string]any)
	if raw, exists := object["query"]; exists && raw != nil && query == nil {
		return "", false
	}
	used := map[string]bool{}
	parts := strings.Split(u.Path, "/")
	var escaped []string
	for _, part := range parts {
		if !strings.HasPrefix(part, "[") || !strings.HasSuffix(part, "]") {
			escaped = append(escaped, url.PathEscape(part))
			continue
		}
		optional := strings.HasPrefix(part, "[[...") && strings.HasSuffix(part, "]]")
		catchall := optional || strings.HasPrefix(part, "[...")
		name := strings.Trim(part, "[]")
		name = strings.TrimPrefix(name, "...")
		if name == "" {
			return "", false
		}
		used[name] = true
		v, exists := query[name]
		if optional && (!exists || v == nil) {
			continue
		}
		values, valid := nextQueryValues(v)
		if !valid || len(values) == 0 || (!catchall && len(values) != 1) {
			return "", false
		}
		for _, value := range values {
			if value == "" || value == "." || value == ".." || strings.ContainsAny(value, "/\\\r\n") {
				return "", false
			}
			escaped = append(escaped, url.PathEscape(value))
		}
	}
	result := strings.Join(escaped, "/")
	if result == "" {
		result = "/"
	}
	extra := url.Values{}
	keys := make([]string, 0, len(query))
	for key := range query {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if used[key] {
			continue
		}
		values, valid := nextQueryValues(query[key])
		if !valid {
			return "", false
		}
		for _, value := range values {
			extra.Add(key, value)
		}
	}
	if encoded := extra.Encode(); encoded != "" {
		result += "?" + encoded
	}
	if hash, ok := object["hash"].(string); ok && hash != "" {
		result += "#" + strings.TrimPrefix(hash, "#")
	}
	return result, true
}

func nextQueryValues(v any) ([]string, bool) {
	switch value := v.(type) {
	case string:
		return []string{value}, true
	case float64:
		return []string{strconv.FormatFloat(value, 'f', -1, 64)}, true
	case int64:
		return []string{strconv.FormatInt(value, 10)}, true
	case int:
		return []string{strconv.Itoa(value)}, true
	case bool:
		return []string{strconv.FormatBool(value)}, true
	case []any:
		var out []string
		for _, item := range value {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	default:
		return nil, false
	}
}
