package parse

import (
	"net/url"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"golang.org/x/net/html"
)

// SvelteKitDataRequests recovers server-load endpoints from SSR hydration.
// The two masks represent a cold load and a navigation retaining an independent
// root layout. No route or mask enumeration is performed.
func SvelteKitDataRequests(doc *html.Node, current *url.URL) []base.Request {
	if current == nil || strings.HasSuffix(current.Path, "/__data.json") {
		return nil
	}
	var out []base.Request
	seen := map[string]bool{}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "script" {
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				if child.Type != html.TextNode || !strings.Contains(child.Data, "__sveltekit_") {
					continue
				}
				for _, mask := range svelteHydrationMasks([]byte(child.Data)) {
					u := *current
					u.Fragment = ""
					u.RawPath = strings.TrimSuffix(current.EscapedPath(), "/") + "/__data.json"
					u.Path, _ = url.PathUnescape(u.RawPath)
					q := u.Query()
					for key := range q {
						if strings.HasPrefix(key, "x-sveltekit-") {
							return // reserved keys are not legal page query inputs
						}
					}
					if strings.HasSuffix(current.EscapedPath(), "/") {
						q.Set("x-sveltekit-trailing-slash", "1")
					}
					q.Set("x-sveltekit-invalidated", mask)
					u.RawQuery = q.Encode()
					if !seen[u.String()] {
						seen[u.String()] = true
						out = append(out, base.Request{Raw: u.String(), Method: "GET", Source: "svelte-data:hydration"})
					}
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	return out
}

func svelteHydrationMasks(src []byte) []string {
	lexer := NewLexer(src)
	var tokens []Token
	for t := lexer.Next(); t.Kind != TokEOF; t = lexer.Next() {
		if t.Kind != TokComment {
			tokens = append(tokens, t)
		}
	}
	// Match brackets once; strings, templates and regexes remain opaque tokens.
	pairs := map[int]int{}
	var stack []int
	for i, t := range tokens {
		if t.Kind != TokPunct {
			continue
		}
		switch t.Text(src) {
		case "[", "{", "(":
			stack = append(stack, i)
		case "]", "}", ")":
			if len(stack) == 0 {
				return nil
			}
			j := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if tokens[j].Text(src)+t.Text(src) != "[]" && tokens[j].Text(src)+t.Text(src) != "{}" && tokens[j].Text(src)+t.Text(src) != "()" {
				return nil
			}
			pairs[j] = i
		}
	}
	if len(stack) != 0 {
		return nil
	}
	// Split direct members only, skipping nested values without evaluating JS.
	members := func(start int) [][2]int {
		end, ok := pairs[start]
		if !ok {
			return nil
		}
		var out [][2]int
		begin := start + 1
		for i := begin; i < end; i++ {
			if j, ok := pairs[i]; ok {
				i = j
			} else if tokens[i].Text(src) == "," {
				out = append(out, [2]int{begin, i})
				begin = i + 1
			}
		}
		if begin < end {
			out = append(out, [2]int{begin, end})
		}
		return out
	}
	property := func(start int, name string) int {
		for _, m := range members(start) {
			if m[1]-m[0] >= 3 && tokens[m[0]].Value(src) == name && tokens[m[0]+1].Text(src) == ":" {
				return m[0] + 2
			}
		}
		return -1
	}
	for i := 0; i+3 < len(tokens); i++ {
		if tokens[i].Text(src) != "." || tokens[i+1].Text(src) != "start" || tokens[i+2].Text(src) != "(" {
			continue
		}
		args := members(i + 2)
		if len(args) != 3 || tokens[args[2][0]].Text(src) != "{" {
			continue
		}
		obj := args[2][0]
		ids, data := property(obj, "node_ids"), property(obj, "data")
		if ids < 0 || data < 0 || tokens[ids].Text(src) != "[" || tokens[data].Text(src) != "[" {
			continue
		}
		nodes := members(data)
		if len(nodes) == 0 || len(nodes) > 32 || len(nodes) != len(members(ids)) {
			continue
		}
		mask := make([]byte, len(nodes))
		rootIndependent := false
		valid := true
		for j, node := range nodes {
			mask[j] = '0'
			if node[1]-node[0] == 1 && tokens[node[0]].Text(src) == "null" {
				continue
			}
			if tokens[node[0]].Text(src) != "{" {
				valid = false
				break
			}
			typ := property(node[0], "type")
			if typ < 0 || tokens[typ].Kind != TokString || tokens[typ].Value(src) != "data" {
				valid = false
				break
			}
			mask[j] = '1'
			if j == 0 {
				uses := property(node[0], "uses")
				rootIndependent = uses >= 0 && tokens[uses].Text(src) == "{" && pairs[uses] == uses+1
			}
		}
		if !valid || !strings.ContainsRune(string(mask), '1') {
			continue
		}
		out := []string{string(mask)}
		if rootIndependent && len(mask) > 1 {
			mask[0] = '0'
			if strings.ContainsRune(string(mask), '1') {
				out = append(out, string(mask))
			}
		}
		return out
	}
	return nil
}
