package treesitter

import (
	"strings"

	"github.com/odvcencio/gotreesitter"
)

const maxRequestObjectAliasDepth = 16

type objectBindingKey struct {
	scope uint32
	name  string
}

type objectBinding struct {
	decl     uint32
	value    *gotreesitter.Node
	constant bool
	unsafe   bool
	alias    *objectBinding
}

// collectObjectBindings records lexical object declarations before call
// extraction so request options can be resolved independently of source order.
func (e *extractor) collectObjectBindings(root *gotreesitter.Node) {
	e.walk(root, func(n *gotreesitter.Node) {
		if n.Type(e.lang) != "variable_declarator" {
			return
		}
		nameNode := n.ChildByFieldName("name", e.lang)
		if nameNode == nil {
			return
		}
		declaration := n.Parent()
		kind := ""
		constant := false
		if declaration != nil {
			words := strings.Fields(declaration.Text(e.src))
			if len(words) > 0 {
				kind = words[0]
				constant = kind == "const"
			}
		}
		value := n.ChildByFieldName("value", e.lang)
		scope := e.declarationScope(nameNode, kind == "var")
		for _, name := range patternNames(nameNode, e.src, e.lang) {
			key := objectBindingKey{scope: scope, name: name}
			binding := &objectBinding{
				decl: n.StartByte(), value: value,
				constant: constant, unsafe: !constant || value == nil,
			}
			e.objectBindings[key] = append(e.objectBindings[key], binding)
		}
	})

	// Alias edges preserve object identity. Any mutation of one alias invalidates
	// every binding that may refer to the same object.
	for _, bindings := range e.objectBindings {
		for _, binding := range bindings {
			if !binding.constant || binding.value == nil {
				continue
			}
			value := unwrapRequestObject(binding.value, e.lang)
			if value == nil || value.Type(e.lang) != "identifier" {
				continue
			}
			if target, _ := e.lookupObjectBinding(value, false); target != nil {
				binding.alias = target
			}
		}
	}

	e.walk(root, func(n *gotreesitter.Node) {
		switch n.Type(e.lang) {
		case "assignment_expression", "augmented_assignment_expression":
			e.invalidateObjectRoot(n.ChildByFieldName("left", e.lang))
		case "update_expression":
			children := namedChildren(n)
			if len(children) > 0 {
				e.invalidateObjectRoot(children[0])
			}
		case "unary_expression":
			if strings.HasPrefix(strings.TrimSpace(n.Text(e.src)), "delete ") {
				children := namedChildren(n)
				if len(children) > 0 {
					e.invalidateObjectRoot(children[len(children)-1])
				}
			}
		case "call_expression":
			e.invalidateMutatingCall(n)
		}
	})

	for changed := true; changed; {
		changed = false
		for _, bindings := range e.objectBindings {
			for _, binding := range bindings {
				if binding.alias == nil {
					continue
				}
				if binding.unsafe || binding.alias.unsafe {
					if !binding.unsafe || !binding.alias.unsafe {
						binding.unsafe = true
						binding.alias.unsafe = true
						changed = true
					}
				}
			}
		}
	}
}

func (e *extractor) declarationScope(n *gotreesitter.Node, functionScoped bool) uint32 {
	for cur := n; cur != nil; cur = cur.Parent() {
		typ := cur.Type(e.lang)
		if isFunctionScope(typ) || typ == "program" {
			return cur.StartByte()
		}
		if !functionScoped && isLexicalBlockScope(typ) {
			return cur.StartByte()
		}
	}
	return 0
}

func isFunctionScope(typ string) bool {
	switch typ {
	case "function_declaration", "function_expression", "arrow_function",
		"generator_function", "generator_function_declaration", "method_definition":
		return true
	default:
		return false
	}
}

func isLexicalBlockScope(typ string) bool {
	switch typ {
	case "statement_block", "for_statement", "for_in_statement", "catch_clause", "switch_body":
		return true
	default:
		return false
	}
}

func patternNames(n *gotreesitter.Node, src []byte, lang *gotreesitter.Language) []string {
	if n == nil {
		return nil
	}
	switch n.Type(lang) {
	case "identifier", "shorthand_property_identifier_pattern":
		return []string{n.Text(src)}
	case "pair_pattern":
		return patternNames(n.ChildByFieldName("value", lang), src, lang)
	case "assignment_pattern":
		return patternNames(n.ChildByFieldName("left", lang), src, lang)
	case "rest_pattern":
		children := namedChildren(n)
		if len(children) == 1 {
			return patternNames(children[0], src, lang)
		}
	}
	var names []string
	for _, child := range namedChildren(n) {
		names = append(names, patternNames(child, src, lang)...)
	}
	return names
}

func unwrapRequestObject(n *gotreesitter.Node, lang *gotreesitter.Language) *gotreesitter.Node {
	for n != nil && n.Type(lang) == "parenthesized_expression" {
		children := namedChildren(n)
		if len(children) != 1 {
			return nil
		}
		n = children[0]
	}
	return n
}

func (e *extractor) lookupObjectBinding(identifier *gotreesitter.Node, allowForward bool) (*objectBinding, bool) {
	if identifier == nil || !isObjectIdentifier(identifier.Type(e.lang)) {
		return nil, false
	}
	name := identifier.Text(e.src)
	position := identifier.StartByte()
	for scope := identifier.Parent(); scope != nil; scope = scope.Parent() {
		if !isFunctionScope(scope.Type(e.lang)) && scope.Type(e.lang) != "program" && !isLexicalBlockScope(scope.Type(e.lang)) {
			continue
		}
		scopeID := scope.StartByte()
		if e.scopes.parameters[scopeID][name] {
			return nil, true
		}
		bindings := e.objectBindings[objectBindingKey{scope: scopeID, name: name}]
		if len(bindings) == 0 {
			continue
		}
		var selected *objectBinding
		for _, binding := range bindings {
			if binding.decl <= position && (selected == nil || binding.decl >= selected.decl) {
				selected = binding
			}
		}
		if selected == nil {
			selected = bindings[0]
			if !allowForward {
				return nil, true
			}
		}
		return selected, true
	}
	return nil, false
}

func (e *extractor) resolveObjectLiteral(n *gotreesitter.Node) (*gotreesitter.Node, bool) {
	return e.resolveObjectLiteralSeen(n, map[*objectBinding]bool{}, 0)
}

func (e *extractor) resolveObjectLiteralSeen(n *gotreesitter.Node, seen map[*objectBinding]bool, depth int) (*gotreesitter.Node, bool) {
	if depth > maxRequestObjectAliasDepth {
		return nil, false
	}
	n = unwrapRequestObject(n, e.lang)
	if n == nil {
		return nil, false
	}
	if n.Type(e.lang) == "object" {
		return n, true
	}
	if !isObjectIdentifier(n.Type(e.lang)) {
		return nil, false
	}
	binding, _ := e.lookupObjectBinding(n, false)
	if binding == nil || !binding.constant || binding.unsafe || seen[binding] {
		return nil, false
	}
	seen[binding] = true
	return e.resolveObjectLiteralSeen(binding.value, seen, depth+1)
}

func isObjectIdentifier(typ string) bool {
	return typ == "identifier" || typ == "shorthand_property_identifier"
}

func (e *extractor) fetchOptionsSafe(n *gotreesitter.Node) bool {
	options, ok := e.resolveObjectLiteral(n)
	if !ok {
		return false
	}
	method := e.objField(options, "method")
	if method == nil {
		return true
	}
	value, certain := e.literal(method)
	return certain && isKnownHTTPVerb(value)
}

func isKnownHTTPVerb(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "TRACE", "CONNECT":
		return true
	default:
		return false
	}
}

func rootObjectIdentifier(n *gotreesitter.Node, lang *gotreesitter.Language) *gotreesitter.Node {
	if n == nil {
		return nil
	}
	switch n.Type(lang) {
	case "identifier":
		return n
	case "member_expression", "subscript_expression":
		return rootObjectIdentifier(n.ChildByFieldName("object", lang), lang)
	case "parenthesized_expression":
		children := namedChildren(n)
		if len(children) == 1 {
			return rootObjectIdentifier(children[0], lang)
		}
	}
	return nil
}

func (e *extractor) invalidateObjectRoot(n *gotreesitter.Node) {
	identifier := rootObjectIdentifier(n, e.lang)
	if binding, _ := e.lookupObjectBinding(identifier, true); binding != nil {
		binding.unsafe = true
	}
}

func (e *extractor) invalidateMutatingCall(n *gotreesitter.Node) {
	function := n.ChildByFieldName("function", e.lang)
	if function == nil {
		return
	}
	args := namedChildren(n.ChildByFieldName("arguments", e.lang))
	if function.Type(e.lang) == "member_expression" {
		object := function.ChildByFieldName("object", e.lang)
		property := function.ChildByFieldName("property", e.lang)
		if property == nil {
			return
		}
		switch strings.Trim(property.Text(e.src), `"'`) {
		case "assign", "defineProperty", "defineProperties", "setPrototypeOf":
			if object != nil && object.Type(e.lang) == "identifier" && object.Text(e.src) == "Object" && len(args) > 0 {
				e.invalidateObjectRoot(args[0])
			}
		case "set", "add", "delete", "clear", "push", "pop", "shift", "unshift", "splice", "sort", "reverse", "fill", "copyWithin":
			e.invalidateObjectRoot(object)
		}
	}
}
