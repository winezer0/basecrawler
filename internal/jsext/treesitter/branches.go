package treesitter

import (
	"strings"

	"github.com/odvcencio/gotreesitter"
	"github.com/winezer0/basecrawler/internal/jsext"
)

// collectConditionalBranches uses source ranges: synthesized grammar nodes may
// not have a complete Parent chain, especially in else-if and single statements.
func (e *extractor) collectConditionalBranches(root *gotreesitter.Node) {
	add := func(n *gotreesitter.Node) {
		if n != nil {
			e.conditionalRanges = append(e.conditionalRanges, jsext.ByteRange{Start: int(n.StartByte()), End: int(n.EndByte())})
		}
	}
	callbacks := e.callbackBindings(root)
	deferred := func(value *gotreesitter.Node) {
		if value == nil {
			return
		}
		if value.Type(e.lang) == "identifier" {
			value = e.callbackBinding(value.Text(e.src), callbacks)
		}
		if value != nil && (value.Type(e.lang) == "arrow_function" || value.Type(e.lang) == "function_expression" || value.Type(e.lang) == "function_declaration") {
			add(value)
		}
	}
	e.walk(root, func(n *gotreesitter.Node) {
		switch n.Type(e.lang) {
		case "jsx_attribute":
			children := namedChildren(n)
			if len(children) > 1 && jsext.IsInteractionHandler(children[0].Text(e.src)) {
				for _, value := range namedChildren(children[1]) {
					deferred(value)
				}
			}
		case "assignment_expression":
			left := n.ChildByFieldName("left", e.lang)
			if left != nil && left.Type(e.lang) == "member_expression" {
				property := left.ChildByFieldName("property", e.lang)
				if property != nil && jsext.IsInteractionHandler(property.Text(e.src)) {
					deferred(n.ChildByFieldName("right", e.lang))
				}
			}
		case "pair":
			key := n.ChildByFieldName("key", e.lang)
			if key != nil && jsext.IsInteractionHandler(strings.Trim(key.Text(e.src), "'\"")) {
				value := n.ChildByFieldName("value", e.lang)
				deferred(value)
			}
		case "call_expression":
			fn := n.ChildByFieldName("function", e.lang)
			if fn != nil {
				property := fn.ChildByFieldName("property", e.lang)
				args := namedChildren(n.ChildByFieldName("arguments", e.lang))
				if property != nil && property.Text(e.src) == "addEventListener" && len(args) > 1 {
					value := args[1]
					deferred(value)
				}
			}
		case "if_statement", "ternary_expression":
			condition := n.ChildByFieldName("condition", e.lang)
			if _, known := e.literalTruth(condition); known {
				return
			}
			if condition != nil {
				e.conditionalRanges = append(e.conditionalRanges, jsext.ByteRange{Start: int(condition.EndByte()), End: int(n.EndByte())})
			}
		case "binary_expression":
			op := n.ChildByFieldName("operator", e.lang)
			if op == nil {
				return
			}
			switch op.Text(e.src) {
			case "&&", "||", "??":
				if _, known := e.literalTruth(n.ChildByFieldName("left", e.lang)); !known {
					add(n.ChildByFieldName("right", e.lang))
				}
			}
		}
	})
}

func (e *extractor) conditionalCall(call *gotreesitter.Node) bool {
	for _, r := range e.conditionalRanges {
		if r.Start <= int(call.StartByte()) && int(call.EndByte()) <= r.End {
			return true
		}
	}
	return false
}

// Literal tests are safe even when constant bindings cannot model writes.
func (e *extractor) literalTruth(n *gotreesitter.Node) (bool, bool) {
	if n == nil {
		return false, false
	}
	switch n.Type(e.lang) {
	case "parenthesized_expression":
		children := namedChildren(n)
		if len(children) == 1 {
			return e.literalTruth(children[0])
		}
	case "true":
		return true, true
	case "false", "null":
		return false, true
	}
	return false, false
}

// callbackBindings keeps event callback references scoped to their declarations.
func (e *extractor) callbackBindings(root *gotreesitter.Node) map[uint32]map[string]*gotreesitter.Node {
	result := map[uint32]map[string]*gotreesitter.Node{}
	put := func(scope uint32, name string, value *gotreesitter.Node) {
		if result[scope] == nil {
			result[scope] = map[string]*gotreesitter.Node{}
		}
		if _, duplicate := result[scope][name]; duplicate {
			result[scope][name] = nil
		} else {
			result[scope][name] = value
		}
	}
	e.walk(root, func(n *gotreesitter.Node) {
		switch n.Type(e.lang) {
		case "variable_declarator":
			name := n.ChildByFieldName("name", e.lang)
			if name != nil && name.Type(e.lang) == "identifier" {
				put(e.curScope, name.Text(e.src), n.ChildByFieldName("value", e.lang))
			}
		case "function_declaration":
			name := n.ChildByFieldName("name", e.lang)
			if name != nil {
				put(e.scopes.parent[e.curScope], name.Text(e.src), n)
			}
		}
	})
	return result
}
func (e *extractor) callbackBinding(name string, bindings map[uint32]map[string]*gotreesitter.Node) *gotreesitter.Node {
	for scope, depth := e.curScope, 0; depth < maxScopeDepth; depth++ {
		if value, exists := bindings[scope][name]; exists {
			return value
		}
		if e.scopes.parameters[scope][name] {
			return nil
		}
		parent, ok := e.scopes.parent[scope]
		if !ok || parent == scope {
			return nil
		}
		scope = parent
	}
	return nil
}
