package parse

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsext"
	"golang.org/x/net/html"
)

// NextFlightRequests builds speculative protocol variants from same-origin links
// on an App Router page. These are not observed browser requests or logical page
// targets; the crawler does not schedule them automatically. Cache keys follow
// Next's header-derived SHA-256/96-bit algorithm.
//
// Deprecated: use ordinary HTML links as crawl targets and ParseFlight only for
// an RSC response that was actually fetched or observed.
func NextFlightRequests(doc *html.Node, links []base.Request, current *url.URL, response http.Header) []base.Request {
	if current == nil || current.Query().Has("_rsc") {
		return nil
	}
	app := false
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "script" {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.TextNode && strings.Contains(c.Data, "self.__next_f.push(") {
					app = true
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	if doc != nil {
		walk(doc)
	}
	if !app {
		return nil
	}
	segment := "0"
	headers := map[string]string{"Rsc": "1", "Next-Router-Prefetch": "1", "Next-Url": current.EscapedPath(), "Accept": "text/x-component"}
	if strings.Contains(strings.ToLower(response.Get("Vary")), "next-router-segment-prefetch") {
		segment = "/_tree"
		headers["Next-Router-Segment-Prefetch"] = segment
	}
	sum := sha256.Sum256([]byte("1," + segment + ",0," + current.EscapedPath()))
	key := base64.RawURLEncoding.EncodeToString(sum[:12])
	seen := map[string]bool{}
	var out []base.Request
	for _, link := range links {
		if link.Source != "a" || link.Confidence != "" || strings.HasPrefix(link.Raw, "#") {
			continue
		}
		u, err := url.Parse(link.Raw)
		if err != nil {
			continue
		}
		u = current.ResolveReference(u)
		if u.Scheme != current.Scheme || u.Host != current.Host || u.User != nil || u.Fragment != "" || u.Query().Has("_rsc") || base.IsStaticAsset(u.Path) {
			continue
		}
		// Data prefetching should not repeat a page's own navigation request.
		if u.Path == current.Path && u.RawQuery == current.RawQuery {
			continue
		}
		if u.RawQuery != "" {
			u.RawQuery += "&"
		}
		u.RawQuery += "_rsc=" + key
		if seen[u.String()] {
			continue
		}
		seen[u.String()] = true
		out = append(out, base.Request{Raw: u.String(), Method: "GET", Source: "next-rsc:prefetch", Kind: "rsc", Headers: headers})
	}
	return out
}

// ParseFlight extracts URL values from JSON model/import records. It does not
// execute server components or treat binary/text records as JavaScript. T records
// are length-prefixed (UTF-8 bytes), so embedded newlines cannot forge records.
func ParseFlight(body []byte) []base.Request {
	var out []base.Request
	visitFlightModels(body, func(_ string, line []byte) {
		for _, r := range fromFlightModelJSON(line) {
			r.Source = "next-rsc:model"
			out = append(out, r)
		}
	})
	return out
}

func fromFlightModelJSON(body []byte) []base.Request {
	var value any
	if len(body) == 0 || json.Unmarshal(body, &value) != nil {
		return nil
	}
	var out []base.Request
	walkFlightModelJSON(value, &out, 0, "", "")
	return out
}

func walkFlightModelJSON(value any, out *[]base.Request, depth int, field, actionMethod string) {
	if depth > 24 || len(*out) >= maxJSONURLs {
		return
	}
	switch item := value.(type) {
	case map[string]any:
		if method := flightFormMethod(item); method != "" && strings.EqualFold(field, "action") {
			actionMethod = method
		}
		if flightURLField(field) {
			if raw, ok := ResolveNextURLObject(item); ok {
				method := actionMethod
				if method == "" {
					method = http.MethodGet
				}
				*out = append(*out, base.Request{Raw: raw, Method: method, Evidence: "bound-route-parameters"})
				return
			}
		}
		siblingActionMethod := flightFormMethod(item)
		keys := make([]string, 0, len(item))
		for key := range item {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			childActionMethod := ""
			if strings.EqualFold(key, "action") {
				childActionMethod = siblingActionMethod
			} else if actionMethod != "" {
				childActionMethod = actionMethod
			}
			walkFlightModelJSON(item[key], out, depth+1, key, childActionMethod)
			if len(*out) >= maxJSONURLs {
				return
			}
		}
	case []any:
		for _, child := range item {
			walkFlightModelJSON(child, out, depth+1, field, actionMethod)
			if len(*out) >= maxJSONURLs {
				return
			}
		}
	case string:
		if strings.HasPrefix(item, "static/") && chunkKindOf(item) != "" {
			item = "/_next/" + item
		}
		if !base.JSONURL(item) {
			return
		}
		method := actionMethod
		if method == "" {
			method = http.MethodGet
		}
		request := base.Request{Raw: item, Method: method}
		// A URL-shaped field does not supply missing dynamic route parameters.
		if flightTextField(field) {
			request.Confidence = "clue"
			request.Evidence = "rendered-text"
		} else if flightFilenameField(field) {
			request.Confidence = "clue"
			request.Evidence = "source-file-metadata"
		} else if isFlightRouteTemplate(item) {
			request.Confidence = "clue"
			request.Evidence = "route-template-metadata"
		} else if flightURLField(field) {
			request.Evidence = "explicit-url-field"
		} else if jsext.IsSourceModulePath(item) {
			request.Confidence = "clue"
			request.Evidence = "source-file-metadata"
		}
		*out = append(*out, request)
	}
}

func flightFormMethod(object map[string]any) string {
	for key, value := range object {
		if !strings.EqualFold(key, "method") {
			continue
		}
		method, ok := value.(string)
		if !ok {
			return ""
		}
		switch strings.ToUpper(strings.TrimSpace(method)) {
		case http.MethodGet, http.MethodPost:
			return strings.ToUpper(strings.TrimSpace(method))
		default:
			return ""
		}
	}
	return ""
}

func flightTextField(field string) bool {
	switch strings.ToLower(field) {
	case "children", "text", "texttocopy", "code":
		return true
	}
	return false
}

func flightFilenameField(field string) bool {
	switch strings.ToLower(field) {
	case "filename", "sourcefile", "sourcefilename":
		return true
	}
	return false
}

func isFlightRouteTemplate(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	for _, segment := range strings.Split(u.Path, "/") {
		if len(segment) > 2 && segment[0] == '[' && segment[len(segment)-1] == ']' {
			return true
		}
	}
	return false
}

func flightURLField(field string) bool {
	switch strings.ToLower(field) {
	case "action", "endpoint", "href", "link", "src", "uri", "url":
		return true
	default:
		return false
	}
}

func visitFlightModels(body []byte, visit func(string, []byte)) {
	for len(body) > 0 {
		colon := bytes.IndexByte(body, ':')
		if colon < 0 || colon > 16 {
			break
		}
		// Anonymous resource hints have no row id and are newline delimited.
		if colon == 0 {
			_, rest, ok := bytes.Cut(body, []byte{'\n'})
			if !ok {
				break
			}
			body = rest
			continue
		}
		if _, err := strconv.ParseUint(string(body[:colon]), 16, 64); err != nil {
			break
		}
		id := string(body[:colon])
		body = body[colon+1:]
		if len(body) > 0 && strings.ContainsRune("TAOobUSsLlGgMmV", rune(body[0])) {
			comma := bytes.IndexByte(body, ',')
			if comma < 2 || comma > 17 {
				break
			}
			n, err := strconv.ParseUint(string(body[1:comma]), 16, 64)
			body = body[comma+1:]
			if err != nil || n > uint64(len(body)) {
				break
			}
			body = body[n:]
			body = bytes.TrimLeft(body, "\r\n")
			continue
		}
		line, rest, ok := bytes.Cut(body, []byte{'\n'})
		body = rest
		if !ok {
			body = nil
		}
		line = bytes.TrimSpace(line)
		if len(line) > 0 && line[0] == 'I' {
			line = line[1:]
		}
		// Hints, errors, debug records and unknown binary tags are not models.
		if !json.Valid(line) {
			continue
		}
		visit(id, line)
	}
}
