package routeexec

import (
	"fmt"
	"strings"
)

// A bounded structural reader preserves conditions instead of flattening them.
// Unsupported conditions are checked only when a relevant rule actually matches.
type styleDeclaration struct {
	Name      string `json:"name"`
	Value     string `json:"value"`
	Important bool   `json:"important"`
}
type styleRule struct {
	Selector     string             `json:"selector"`
	Declarations []styleDeclaration `json:"declarations"`
	Media        []string           `json:"media,omitempty"`
	Unsupported  []string           `json:"unsupported,omitempty"`
	Layer        []int              `json:"layer,omitempty"`
}
type styleParser struct {
	fontFaces  []observedFontFace
	fontSource string
	rules      []styleRule
	layers     map[string]int
	registered map[string]bool
	steps      int
}

// styleBoundary respects strings, comments, escaped delimiters and functions.
func styleBoundary(s string, start int, delimiters string) (int, byte, error) {
	quote := byte(0)
	depth := 0
	for i := start; i < len(s); i++ {
		c := s[i]
		if c == '\\' {
			i++
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == '(' || c == '[' {
			depth++
		}
		if c == ')' || c == ']' {
			depth--
			if depth < 0 {
				return 0, 0, fmt.Errorf("unbalanced CSS value")
			}
		}
		if depth == 0 && strings.ContainsRune(delimiters, rune(c)) {
			return i, c, nil
		}
	}
	if depth != 0 || quote != 0 {
		return 0, 0, fmt.Errorf("unterminated CSS value")
	}
	return len(s), 0, nil
}

func stripStyleComments(s string) (string, error) {
	var out strings.Builder
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			out.WriteString(s[i : i+2])
			i++
			continue
		}
		if quote != 0 {
			if s[i] == quote {
				quote = 0
			}
			out.WriteByte(s[i])
			continue
		}
		if s[i] == '"' || s[i] == '\'' {
			quote = s[i]
		}
		if s[i] == '/' && i+1 < len(s) && s[i+1] == '*' {
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return "", fmt.Errorf("unterminated CSS comment")
			}
			i += end + 3
			continue
		}
		out.WriteByte(s[i])
	}
	return out.String(), nil
}

func styleDeclarations(s string) ([]styleDeclaration, error) {
	var out []styleDeclaration
	for start := 0; start < len(s); {
		end, _, err := styleBoundary(s, start, ";")
		if err != nil {
			return nil, err
		}
		text := strings.TrimSpace(s[start:end])
		start = end + 1
		colon, _, err := styleBoundary(text, 0, ":")
		if err != nil {
			return nil, err
		}
		if colon == len(text) {
			continue
		}
		name := strings.TrimSpace(text[:colon])
		if !strings.HasPrefix(name, "--") {
			name = strings.ToLower(name)
		}
		value := strings.TrimSpace(text[colon+1:])
		if name == "" || value == "" {
			continue
		}
		important := false
		if bang, _, _ := styleBoundary(value, 0, "!"); bang < len(value) && strings.EqualFold(strings.TrimSpace(value[bang+1:]), "important") {
			important = true
			value = strings.TrimSpace(value[:bang])
		}
		out = append(out, styleDeclaration{Name: name, Value: value, Important: important})
	}
	return out, nil
}

func (p *styleParser) parse(body, parent string, media, unsupported []string, layer []int, layerName string, depth int) error {
	if depth > 32 {
		return fmt.Errorf("CSS nesting limit")
	}
	for start := 0; start < len(body); {
		p.steps++
		if p.steps > 40000 || len(p.rules) > 20000 {
			return fmt.Errorf("CSS rule limit")
		}
		end, delimiter, err := styleBoundary(body, start, ";{}")
		if err != nil {
			return err
		}
		header := strings.TrimSpace(body[start:end])
		start = end + 1
		if delimiter == '}' {
			return fmt.Errorf("unexpected CSS closing brace")
		}
		if delimiter != '{' {
			if strings.HasPrefix(strings.ToLower(header), "@layer ") {
				for _, name := range strings.Split(header[7:], ",") {
					p.layer(layerName, strings.TrimSpace(name))
				}
			} else if parent != "" && header != "" {
				decls, err := styleDeclarations(header)
				if err != nil {
					return err
				}
				if len(decls) > 0 {
					p.rules = append(p.rules, styleRule{parent, decls, media, unsupported, layer})
				}
			} else if strings.HasPrefix(strings.ToLower(header), "@import") {
				return fmt.Errorf("CSS @import requires an observed stylesheet dependency: %.200s", header)
			}
			continue
		}
		// Find the matching block, keeping braces in strings and functions intact.
		blockStart := start
		nesting := 1
		for nesting > 0 {
			at, delim, err := styleBoundary(body, start, "{}")
			if err != nil {
				return err
			}
			if delim == 0 {
				return fmt.Errorf("unclosed CSS block")
			}
			if delim == '{' {
				nesting++
			} else {
				nesting--
			}
			start = at + 1
		}
		block := body[blockStart : start-1]
		lower := strings.ToLower(header)
		switch {
		case strings.HasPrefix(lower, "@media "):
			err = p.parse(block, parent, appendCopy(media, header[7:]), unsupported, layer, layerName, depth+1)
		case lower == "@layer" || strings.HasPrefix(lower, "@layer "):
			name := strings.TrimSpace(header[6:])
			if name == "" {
				name = fmt.Sprintf("#anonymous-%d", p.steps)
			}
			path, ranks := p.layer(layerName, name)
			err = p.parse(block, parent, media, unsupported, ranks, path, depth+1)
		case strings.HasPrefix(lower, "@property "):
			if p.registered == nil {
				p.registered = map[string]bool{}
			}
			p.registered[strings.TrimSpace(header[10:])] = true
		case lower == "@font-face":
			declarations, parseErr := styleDeclarations(block)
			if parseErr != nil {
				return parseErr
			}
			if len(p.fontFaces) >= 128 {
				return fmt.Errorf("font face limit")
			}
			p.fontFaces = append(p.fontFaces, observedFontFace{Declarations: declarations, Source: p.fontSource, Conditional: len(media) > 0 || len(unsupported) > 0})
		case strings.HasPrefix(lower, "@keyframes "), strings.HasPrefix(lower, "@-webkit-keyframes "):
			// These are not element declarations; animations are not time-rendered.
		case strings.HasPrefix(lower, "@"):
			err = p.parse(block, parent, media, appendCopy(unsupported, header), layer, layerName, depth+1)
		default:
			selector := header
			if parent != "" {
				selector, err = nestedStyleSelector(parent, selector)
				if err != nil {
					return err
				}
			}
			err = p.parse(block, selector, media, unsupported, layer, layerName, depth+1)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func nestedStyleSelector(parent, children string) (string, error) {
	var out []string
	for start := 0; start < len(children); {
		end, _, err := styleBoundary(children, start, ",")
		if err != nil {
			return "", err
		}
		child := strings.TrimSpace(children[start:end])
		start = end + 1
		var expanded strings.Builder
		quote := byte(0)
		replaced := false
		for i := 0; i < len(child); i++ {
			c := child[i]
			if c == '\\' && i+1 < len(child) {
				expanded.WriteString(child[i : i+2])
				i++
				continue
			}
			if quote != 0 {
				if c == quote {
					quote = 0
				}
				expanded.WriteByte(c)
				continue
			}
			if c == '"' || c == '\'' {
				quote = c
			}
			if c == '&' {
				expanded.WriteString(":is(" + parent + ")")
				replaced = true
			} else {
				expanded.WriteByte(c)
			}
		}
		value := expanded.String()
		if !replaced {
			value = ":is(" + parent + ") " + value
		}
		out = append(out, value)
	}
	return strings.Join(out, ","), nil
}

func appendCopy(values []string, value string) []string {
	return append(append([]string(nil), values...), strings.TrimSpace(value))
}

func (p *styleParser) layer(parent, name string) (string, []int) {
	path := parent
	ranks := []int{}
	if parent != "" {
		for _, part := range strings.Split(parent, ".") {
			if len(ranks) == 0 {
				path = part
			} else {
				path = strings.Join(strings.Split(parent, ".")[:len(ranks)+1], ".")
			}
			ranks = append(ranks, p.layers[path])
		}
		path = parent
	}
	for _, part := range strings.Split(name, ".") {
		prefix := path
		if path != "" {
			path += "."
		}
		path += part
		if _, ok := p.layers[path]; !ok {
			count := 0
			for key := range p.layers {
				if at := strings.LastIndex(key, "."); (at < 0 && prefix == "") || (at >= 0 && key[:at] == prefix) {
					count++
				}
			}
			p.layers[path] = count
		}
		ranks = append(ranks, p.layers[path])
	}
	return path, ranks
}
