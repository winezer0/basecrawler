package parse

import (
	"net/url"
	"strings"

	"github.com/winezer0/basecrawler/base"
	"golang.org/x/net/html"
)

// FormDefaultQuery collects original successful controls, never guessed test
// data or all select/radio alternatives. It models submission without a clicked
// submit button. Oversized forms are rejected in full rather than truncated.
func FormDefaultQuery(form *html.Node) (string, bool) {
	root := form
	for root.Parent != nil {
		root = root.Parent
	}
	id, _ := base.AttrVal(form, "id")
	values := url.Values{}
	radioPositions := map[string]int{}
	count, size := 0, 0
	complete := true
	var walk func(*html.Node, int)
	walk = func(n *html.Node, depth int) {
		if !complete {
			return
		}
		if depth > 128 {
			complete = false
			return
		}
		if n.Type == html.ElementNode {
			tag := strings.ToLower(n.Data)
			if tag == "input" || tag == "select" || tag == "textarea" {
				owner := n.Parent
				for owner != nil && !(owner.Type == html.ElementNode && strings.EqualFold(owner.Data, "form")) {
					owner = owner.Parent
				}
				if explicit, ok := base.AttrVal(n, "form"); ok {
					if id == "" || explicit != id {
						owner = nil
					} else {
						owner = form
					}
				}
				if owner == form && !defaultDisabled(n) {
					name, _ := base.AttrVal(n, "name")
					if name != "" {
						count++
						if count > 128 {
							complete = false
							return
						}
						add := func(v string) {
							size += len(name) + len(v)
							if size > 16384 {
								complete = false
								return
							}
							values.Add(name, v)
						}
						switch tag {
						case "textarea":
							add(normalizeFormLines(nodeText(n)))
						case "select":
							var options, selected []*html.Node
							var collect func(*html.Node)
							collect = func(p *html.Node) {
								for c := p.FirstChild; c != nil; c = c.NextSibling {
									if c.Type == html.ElementNode && strings.EqualFold(c.Data, "option") {
										options = append(options, c)
										if _, ok := base.AttrVal(c, "selected"); ok {
											selected = append(selected, c)
										}
									} else {
										collect(c)
									}
								}
							}
							collect(n)
							_, multiple := base.AttrVal(n, "multiple")
							if !multiple {
								if len(selected) > 0 {
									selected = selected[len(selected)-1:]
								} else {
									display, _ := base.AttrVal(n, "size")
									if display == "" || display == "0" || display == "1" {
										for _, o := range options {
											if !defaultDisabled(o) {
												selected = []*html.Node{o}
												break
											}
										}
									}
								}
							}
							for _, o := range selected {
								if !defaultDisabled(o) {
									v, ok := base.AttrVal(o, "value")
									if !ok {
										v = strings.Join(strings.Fields(nodeText(o)), " ")
									}
									add(normalizeFormLines(v))
								}
							}
						case "input":
							typ, _ := base.AttrVal(n, "type")
							typ = strings.ToLower(strings.TrimSpace(typ))
							v, has := base.AttrVal(n, "value")
							switch typ {
							case "button", "submit", "reset", "image", "file":
							case "radio", "checkbox":
								if _, checked := base.AttrVal(n, "checked"); checked {
									if !has {
										v = "on"
									}
									if typ == "radio" {
										if position, exists := radioPositions[name]; exists {
											v := values[name]
											values[name] = append(v[:position], v[position+1:]...)
										}
										radioPositions[name] = len(values[name])
									}
									add(v)
								}
							default:
								// These inputs have browser-defined sanitization/default behavior.
								// Keep their interface contract, but do not pretend an exact default.
								if typ == "range" || typ == "color" || typ == "number" || typ == "date" || typ == "time" || typ == "month" || typ == "week" || typ == "datetime-local" {
									complete = false
									return
								}
								if _, direction := base.AttrVal(n, "dirname"); direction {
									complete = false
									return
								}
								add(normalizeFormLines(v))
							}
						}
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, depth+1)
		}
	}
	walk(root, 0)
	if !complete {
		return "", false
	}
	query := values.Encode()
	if len(query) > 16384 {
		return "", false
	}
	return query, true
}

func normalizeFormLines(v string) string {
	return strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(v, "\r\n", "\n"), "\r", "\n"), "\n", "\r\n")
}

func defaultDisabled(n *html.Node) bool {
	if _, disabled := base.AttrVal(n, "disabled"); disabled {
		return true
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type != html.ElementNode {
			continue
		}
		if strings.EqualFold(p.Data, "optgroup") {
			if _, disabled := base.AttrVal(p, "disabled"); disabled {
				return true
			}
		}
		if !strings.EqualFold(p.Data, "fieldset") {
			continue
		}
		if _, disabled := base.AttrVal(p, "disabled"); !disabled {
			continue
		}
		var legend *html.Node
		for c := p.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && strings.EqualFold(c.Data, "legend") {
				legend = c
				break
			}
		}
		exempt := false
		for c := n; c != nil && c != p; c = c.Parent {
			if c == legend {
				exempt = true
				break
			}
		}
		if !exempt {
			return true
		}
	}
	return false
}
