package goja

import (
	"io"
	"net/url"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/token"
	"golang.org/x/net/html"

	"github.com/winezer0/basecrawler/internal/jsext"
)

// Extract a complete, bounded script carrier, not document.write execution.
// The normal frontier still owns URL resolution, scope, suffixes and fetching.
func (e *extractor) documentWriteScripts(call *ast.CallExpression) []jsext.Request {
	member, ok := call.Callee.(*ast.DotExpression)
	if !ok || (member.Identifier.Name.String() != "write" && member.Identifier.Name.String() != "writeln") {
		return nil
	}
	receiver, ok := member.Left.(*ast.Identifier)
	if !ok || receiver.Name.String() != "document" || e.lexicalBindingAt("document", int(receiver.Idx0())) != nil ||
		len(call.ArgumentList) == 0 || len(call.ArgumentList) > 8 || e.documentWrites >= 32 || !e.unmodifiedDocumentWrites() {
		return nil
	}
	e.documentWrites++
	var text strings.Builder
	work := 256
	for _, arg := range call.ArgumentList {
		if !e.documentWriteText(arg, &text, &work, 0) {
			return nil
		}
	}
	e.documentWriteHTML += text.Len()
	tokens := html.NewTokenizer(strings.NewReader(text.String()))
	var out []jsext.Request
	pending := ""
	for count := 0; count < 256; count++ {
		kind := tokens.Next()
		if kind == html.ErrorToken {
			if tokens.Err() != io.EOF || pending != "" {
				return nil
			}
			return out
		}
		if kind != html.StartTagToken && kind != html.EndTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		token := tokens.Token()
		switch token.Data {
		case "base", "template", "noscript", "svg", "math", "iframe":
			return nil // Do not invent a changed base, namespace or inert-tree semantics.
		case "script":
			if kind == html.EndTagToken {
				if pending != "" {
					out = append(out, jsext.Request{URL: pending, Method: "GET", Kind: "chunk", Evidence: jsext.EvidenceModule, Confidence: jsext.Certain, Conditional: true})
					pending = ""
				}
				continue
			}
			if kind != html.StartTagToken {
				return nil
			}
			attrs := map[string]string{}
			for _, attr := range token.Attr {
				if _, duplicate := attrs[attr.Key]; duplicate {
					return nil
				}
				attrs[attr.Key] = attr.Val
			}
			if _, legacy := attrs["nomodule"]; legacy {
				return nil
			}
			if attrs["type"] == "" {
				switch strings.ToLower(strings.TrimSpace(attrs["language"])) {
				case "", "javascript", "ecmascript":
				default:
					return nil
				}
			}
			switch strings.ToLower(strings.TrimSpace(attrs["type"])) {
			case "", "module", "text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript":
			default:
				return nil
			}
			raw := strings.TrimSpace(attrs["src"])
			if raw != "" && len(raw) <= 2048 && jsext.IsUsableSourceMapReference(raw) {
				parsed, err := url.Parse(raw)
				if err == nil && parsed.User == nil && (parsed.Scheme == "" || parsed.Scheme == "http" || parsed.Scheme == "https") {
					pending = raw
				}
			}
		}
	}
	return nil
}

// Materialize only string literals, immutable aliases and string addition.
// Tagged templates, coercions and calls can run user code; they remain unknown.
// Check bytes while appending so alias expansion cannot bypass the HTML budget.
func (e *extractor) documentWriteText(expression ast.Expression, out *strings.Builder, work *int, depth int) bool {
	*work--
	if *work < 0 || depth > 16 {
		return false
	}
	switch value := expression.(type) {
	case *ast.StringLiteral:
		text := value.Value.String()
		if len(text)+out.Len()+e.documentWriteHTML > 64<<10 {
			return false
		}
		out.WriteString(text)
		return true
	case *ast.Identifier:
		binding := e.lexicalBindingAt(value.Name.String(), int(value.Idx0()))
		return binding != nil && !binding.invalid && binding.index < int(value.Idx0()) && e.documentWriteText(binding.init, out, work, depth+1)
	case *ast.BinaryExpression:
		return value.Operator == token.PLUS && e.documentWriteText(value.Left, out, work, depth+1) && e.documentWriteText(value.Right, out, work, depth+1)
	}
	return false
}

// Unknown aliases, overwritten globals and dynamic evaluation invalidate the
// builtin assumption. Cache this syntax check once for each analyzed script.
func (e *extractor) unmodifiedDocumentWrites() bool {
	if e.documentWriteSafe != nil {
		return *e.documentWriteSafe
	}
	allowed := map[int]bool{}
	walk(e.program, func(n any) {
		if call, ok := n.(*ast.CallExpression); ok {
			if member, ok := call.Callee.(*ast.DotExpression); ok && (member.Identifier.Name.String() == "write" || member.Identifier.Name.String() == "writeln") {
				if id, ok := member.Left.(*ast.Identifier); ok && id.Name.String() == "document" {
					allowed[int(id.Idx0())] = true
				}
			}
		}
	})
	safe := true
	walk(e.program, func(n any) {
		switch value := n.(type) {
		case *ast.Identifier:
			if value.Name.String() == "document" && !allowed[int(value.Idx0())] {
				_, parameter := e.nearestParameterScope("document", int(value.Idx0()))
				if !parameter && e.lexicalBindingAt("document", int(value.Idx0())) == nil {
					safe = false
				}
			}
		case *ast.AssignExpression:
			if id := rootIdentifier(value.Left); id != nil && globalObject(id.Name.String()) {
				safe = false
			}
		case *ast.CallExpression:
			obj, name := calleeOf(value.Callee)
			if name == "eval" || name == "globalEval" || name == "Function" {
				safe = false
			}
			if obj == "Object" && (name == "assign" || name == "defineProperty" || name == "defineProperties" || name == "setPrototypeOf") && len(value.ArgumentList) > 0 {
				if id := rootIdentifier(value.ArgumentList[0]); id != nil && globalObject(id.Name.String()) {
					safe = false
				}
			}
		case *ast.NewExpression:
			if id, ok := value.Callee.(*ast.Identifier); ok && id.Name.String() == "Function" {
				safe = false
			}
		}
	})
	e.documentWriteSafe = &safe
	return safe
}
