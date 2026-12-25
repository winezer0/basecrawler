package parse

import "github.com/winezer0/basecrawler/internal/jslex"

type Kind = jslex.Kind
type Token = jslex.Token
type Lexer = jslex.Lexer

const (
	TokEOF      = jslex.TokEOF
	TokString   = jslex.TokString
	TokTemplate = jslex.TokTemplate
	TokIdent    = jslex.TokIdent
	TokNumber   = jslex.TokNumber
	TokPunct    = jslex.TokPunct
	TokComment  = jslex.TokComment
	TokRegex    = jslex.TokRegex
)

// NewLexer preserves the parse package lexer API.
func NewLexer(src []byte) *Lexer { return jslex.NewLexer(src) }
