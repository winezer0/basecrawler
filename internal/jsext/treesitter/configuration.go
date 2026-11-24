package treesitter

import "github.com/odvcencio/gotreesitter"

func (e *extractor) stringLoaderConfiguration(object *gotreesitter.Node) bool {
	loader := e.objField(object, "loader")
	if loader == nil || loader.Type(e.lang) != "string" {
		return false
	}
	for _, key := range []string{"component", "element", "children", "method", "handler"} {
		if e.objField(object, key) != nil {
			return false
		}
	}
	return true
}
