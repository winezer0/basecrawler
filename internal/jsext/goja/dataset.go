package goja

import (
	"regexp"
	"strings"

	"github.com/dop251/goja/ast"

	"github.com/winezer0/basecrawler/internal/jsext"
)

func (e *extractor) collectDatasetRequests(root ast.Node, src []byte) {
	source := string(src)
	if !strings.Contains(source, ".dataset.apiRoot") || !strings.Contains(source, ".dataset.apiName") {
		return
	}
	seen := map[string]bool{}
	appendEndpoint := func(apiRoot, apiName string) {
		if apiRoot == "" || apiName == "" {
			return
		}
		endpoint := "/" + strings.Trim(apiRoot, "/") + "/" + strings.Trim(apiName, "/")
		if !urlLike(endpoint) || seen[endpoint] {
			return
		}
		seen[endpoint] = true
		e.out = append(e.out, jsext.Request{
			URL: endpoint, Method: "GET", Confidence: jsext.Certain, Evidence: jsext.EvidenceCall,
		})
	}
	e.walkStatic(root, func(node any) {
		n, ok := node.(*ast.ObjectLiteral)
		if !ok {
			return
		}
		rootField := e.objField(n, "data-api-root")
		nameField := e.objField(n, "data-api-name")
		apiRoot, rootOK := e.eval(rootField)
		apiName, nameOK := e.eval(nameField)
		if !rootOK || !nameOK || apiRoot == "" || apiName == "" {
			return
		}
		appendEndpoint(apiRoot, apiName)
	})
	// Some compilers serialize the same DOM contract as flattened attribute
	// arrays (Angular) or HTML strings (Svelte). Read only adjacent key/value
	// pairs and keep the same source-level dataset-use gate above.
	quote := `[\x27\x22\x60]`
	arrayPair := regexp.MustCompile(quote + `data-api-root` + quote + `\s*,\s*` + quote + `([^\x27\x22\x60]*)` + quote + `\s*,\s*` + quote + `data-api-name` + quote + `\s*,\s*` + quote + `([^\x27\x22\x60]*)` + quote)
	for _, match := range arrayPair.FindAllStringSubmatch(source, -1) {
		appendEndpoint(match[1], match[2])
	}
	for _, attrOrder := range [][2]string{{"data-api-root", "data-api-name"}, {"data-api-name", "data-api-root"}} {
		pair := regexp.MustCompile(regexp.QuoteMeta(attrOrder[0]) + `=` + quote + `([^\x27\x22\x60<>]+)` + quote + `[^>]{0,512}` + regexp.QuoteMeta(attrOrder[1]) + `=` + quote + `([^\x27\x22\x60<>]+)` + quote)
		for _, match := range pair.FindAllStringSubmatch(source, -1) {
			if attrOrder[0] == "data-api-root" {
				appendEndpoint(match[1], match[2])
			} else {
				appendEndpoint(match[2], match[1])
			}
		}
	}
}
