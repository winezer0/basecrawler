package jsext

import (
	"regexp"
	"strings"

	"github.com/winezer0/basecrawler/internal/jslex"
)

// SourceMapComment identifies a directive in a real JavaScript comment.
type SourceMapComment struct {
	Start, End int
	URL        string
}

var sourceMapCommentDirective = regexp.MustCompile(`^[#@][ \t]*sourceMappingURL=([^\s*]+)`)

// SourceMapComments excludes strings, template text and regular expressions.
func SourceMapComments(src []byte) []SourceMapComment {
	lexer := jslex.NewLexer(src)
	var out []SourceMapComment
	for token := lexer.Next(); token.Kind != jslex.TokEOF; token = lexer.Next() {
		if token.Kind != jslex.TokComment {
			continue
		}
		text := token.Text(src)
		if len(text) < 2 {
			continue
		}
		match := sourceMapCommentDirective.FindStringSubmatch(strings.TrimSpace(text[2:]))
		if len(match) == 2 {
			out = append(out, SourceMapComment{int(token.Start), int(token.End), match[1]})
		}
	}
	return out
}
