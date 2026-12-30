package goja

import (
	"net/url"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/winezer0/basecrawler/base"
	"github.com/winezer0/basecrawler/internal/jsext"
)

type constructorTarget struct {
	url     *url.URL
	certain bool
	kind    string
}

// requestURLConstructor is shared by inline and local-variable URL inputs.
// An observed page origin remains symbolic here; no host is invented by AST analysis.
func (e *extractor) requestURLConstructor(value *ast.NewExpression) (constructorTarget, bool) {
	none := constructorTarget{}
	obj, name := calleeOf(value.Callee)
	root := rootIdentifier(value.Callee)
	if !jsext.IsURLConstructor(obj, name) || root == nil || e.damaged[root.Name.String()] ||
		e.lexicalBindingAt(root.Name.String(), int(root.Idx0())) != nil || e.indexLocalRequests().modified["URL"] ||
		len(value.ArgumentList) < 1 || len(value.ArgumentList) > 2 {
		return none, false
	}
	input, certain := e.eval(value.ArgumentList[0])
	if input == "" || len(input) > 8192 || strings.ContainsAny(input, "\\\x00\r\n\t") {
		return none, false
	}
	u, err := url.Parse(input)
	if err != nil || u.User != nil || u.Opaque != "" || strings.HasPrefix(input, "//") {
		return none, false
	}
	kind := ""
	if len(value.ArgumentList) == 2 {
		baseValue := value.ArgumentList[1]
		staticBase, known := e.eval(baseValue)
		if known {
			parent, err := url.Parse(staticBase)
			if err != nil || !parent.IsAbs() || parent.Host == "" || parent.User != nil || parent.Opaque != "" ||
				(parent.Scheme != "http" && parent.Scheme != "https") || strings.Contains(staticBase, "\\") {
				return none, false
			}
			u = parent.ResolveReference(u)
		} else if e.documentOriginExpression(baseValue) {
			if !u.IsAbs() {
				u = (&url.URL{Path: "/"}).ResolveReference(u)
				kind = base.KindDocumentOrigin
			}
		} else {
			kind = base.KindUnresolvedOrigin
		}
	} else if !u.IsAbs() {
		// new URL('/path') without a base throws instead of using the page.
		return none, false
	}
	if !supportedConstructorURL(u) {
		return none, false
	}
	if u.IsAbs() && u.Path == "" {
		u.Path = "/"
	}
	return constructorTarget{url: u, certain: certain, kind: kind}, true
}

// Keep the existing bounded WHATWG subset; unsupported normalization is not guessed.
func supportedConstructorURL(u *url.URL) bool {
	if u == nil || u.User != nil || u.Opaque != "" ||
		u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https" ||
		u.IsAbs() && u.Host == "" || u.Host != strings.ToLower(u.Host) ||
		u.Scheme == "http" && u.Port() == "80" || u.Scheme == "https" && u.Port() == "443" ||
		strings.ContainsAny(u.RawQuery, " '\"<>`\t\r\n") {
		return false
	}
	for _, r := range u.Host {
		if r > 127 {
			return false
		}
	}
	for _, segment := range strings.Split(u.Path, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func (e *extractor) documentOriginExpression(value ast.Expression) bool {
	path := expressionPath(value)
	switch path {
	case "location.origin", "window.location.origin", "globalThis.location.origin", "self.location.origin", "document.location.origin":
	default:
		return false
	}
	root := rootIdentifier(value)
	return root != nil && !e.damaged[root.Name.String()] &&
		e.lexicalBindingAt(root.Name.String(), int(root.Idx0())) == nil && !e.indexLocalRequests().modified["location"]
}
