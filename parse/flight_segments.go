package parse

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/winezer0/basecrawler/base"
)

// FlightRoute describes a server-observed segment tree, never a guessed route.
// Dynamic values are placeholders; Requests applies them only to navigation
// already observed in an App Router document in the same protocol context.
type FlightRoute struct {
	Segment string
	Parts   []FlightRoutePart
}
type FlightRoutePart struct{ Value, Dynamic string }

func encodeFlightSegment(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_@", r))
	}) < 0 {
		return s
	}
	return "!" + base64.RawURLEncoding.EncodeToString([]byte(s))
}

// NextFlightRoutes understands the segment cache tree returned by /_tree.
// Bounds and ancestor tracking reject oversized, cyclic and incomplete trees.
func NextFlightRoutes(body []byte) []FlightRoute {
	models := map[string]any{}
	visitFlightModels(body, func(id string, line []byte) {
		if len(models) < 512 {
			var v any
			if json.Unmarshal(line, &v) == nil {
				models[id] = v
			}
		}
	})
	resolve := func(v any) any {
		for n := 0; n < 16; n++ {
			s, ok := v.(string)
			if !ok || !strings.HasPrefix(s, "$") {
				return v
			}
			id := strings.TrimPrefix(strings.TrimPrefix(s, "$"), "Q")
			next, ok := models[id]
			if !ok {
				return nil
			}
			v = next
		}
		return nil
	}
	var out []FlightRoute
	nodes := 0
	active := map[string]bool{}
	var walk func(any, string, []FlightRoutePart, int)
	walk = func(value any, key string, parts []FlightRoutePart, depth int) {
		if depth > 64 || nodes >= 512 || len(out) >= 32 {
			return
		}
		nodes++
		if ref, ok := value.(string); ok {
			if active[ref] {
				return
			}
			active[ref] = true
			defer delete(active, ref)
		}
		node, ok := resolve(value).(map[string]any)
		if !ok {
			return
		}
		segment, exists := node["s"]
		if !exists {
			if t, ok := node["t"]; ok {
				walk(t, key, parts, depth+1)
			}
			return
		}
		part := ""
		switch s := segment.(type) {
		case string:
			if strings.HasPrefix(s, "__PAGE__") {
				out = append(out, FlightRoute{Segment: key + "/__PAGE__", Parts: append([]FlightRoutePart(nil), parts...)})
				return
			}
			if s != "" {
				part = encodeFlightSegment(s)
				if !(strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")")) {
					parts = append(append([]FlightRoutePart(nil), parts...), FlightRoutePart{Value: s})
				}
			}
		case map[string]any:
			name, nok := s["n"].(string)
			kind, kok := s["t"].(string)
			if !nok || !kok || (kind != "d" && kind != "c" && kind != "oc") {
				return
			}
			part = "$" + kind + "$" + encodeFlightSegment(name)
			parts = append(append([]FlightRoutePart(nil), parts...), FlightRoutePart{Dynamic: kind})
		default:
			return
		}
		if part != "" {
			key += "/" + part
		}
		entries, ok := resolve(node["c"]).([]any)
		if !ok {
			return
		}
		for _, entry := range entries {
			pair, ok := resolve(entry).([]any)
			if !ok || len(pair) != 2 {
				continue
			}
			slot, ok := pair[0].(string)
			if !ok {
				continue
			}
			nextKey := key
			if slot != "children" {
				nextKey += "/@" + encodeFlightSegment(slot)
			}
			walk(pair[1], nextKey, parts, depth+1)
		}
	}
	walk(models["0"], "", nil, 0)
	return out
}

func (r FlightRoute) matches(path string) bool {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	if path == "/" {
		segments = nil
	}
	var match func(int, int) bool
	match = func(i, j int) bool {
		if i == len(r.Parts) {
			return j == len(segments)
		}
		p := r.Parts[i]
		if p.Dynamic == "c" || p.Dynamic == "oc" {
			start := j
			if p.Dynamic == "c" {
				start++
			}
			for k := start; k <= len(segments); k++ {
				if match(i+1, k) {
					return true
				}
			}
			return false
		}
		return j < len(segments) && (p.Dynamic == "d" || p.Value == segments[j]) && match(i+1, j+1)
	}
	// Protocol trees normally have one catch-all. Avoid pathological patterns.
	catchall := 0
	for _, p := range r.Parts {
		if p.Dynamic == "c" || p.Dynamic == "oc" {
			catchall++
		}
	}
	return catchall <= 1 && len(segments) <= 128 && match(0, 0)
}

func NextFlightSegmentRequests(routes []FlightRoute, observed []base.Request) []base.Request {
	var out []base.Request
	seen := map[string]bool{}
	for _, request := range observed {
		u, err := url.Parse(request.Raw)
		if err != nil || u.Host == "" || request.Kind != "rsc" || request.Headers["Rsc"] != "1" || request.Headers["Next-Router-Segment-Prefetch"] != "/_tree" {
			continue
		}
		// Prefer the most specific server-observed route over catch-all layouts.
		best := -1
		score := -1
		for i, r := range routes {
			if !r.matches(u.Path) {
				continue
			}
			n := 0
			for _, p := range r.Parts {
				if p.Dynamic == "" {
					n++
				}
			}
			if n > score {
				best = i
				score = n
			}
		}
		if best < 0 {
			continue
		}
		segment := routes[best].Segment
		headers := map[string]string{}
		for k, v := range request.Headers {
			headers[k] = v
		}
		headers["Next-Router-Segment-Prefetch"] = segment
		sum := sha256.Sum256([]byte("1," + segment + ",0," + headers["Next-Url"]))
		query := u.Query()
		query.Set("_rsc", base64.RawURLEncoding.EncodeToString(sum[:12]))
		u.RawQuery = query.Encode()
		if seen[u.String()] {
			continue
		}
		seen[u.String()] = true
		out = append(out, base.Request{Raw: u.String(), Method: "GET", Kind: "rsc", Source: "next-rsc:segment", Headers: headers})
	}
	return out
}
