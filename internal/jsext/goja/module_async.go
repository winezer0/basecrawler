package goja

import (
	"strings"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/winezer0/basecrawler/internal/jslex"
)

// lowerAsyncModule lifts only normalized module declarations around an async
// static-analysis scope. It neither executes source nor strips declaration bodies.
func lowerAsyncModule(src []byte) []byte {
	first := api.Transform(string(src), api.TransformOptions{Loader: api.LoaderJSX, Format: api.FormatESModule, Platform: api.PlatformBrowser, Target: api.ESNext, TreeShaking: api.TreeShakingFalse, Supported: map[string]bool{"dynamic-import": false}})
	if len(first.Errors) > 0 {
		return nil
	}
	code := first.Code
	lex := jslex.NewLexer(code)
	var tokens []jslex.Token
	for {
		t := lex.Next()
		if t.Kind == jslex.TokEOF {
			break
		}
		if t.Kind != jslex.TokComment {
			tokens = append(tokens, t)
		}
	}
	masked := append([]byte(nil), code...)
	var imports strings.Builder
	depth := 0
	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		word := t.Text(code)
		if depth == 0 && t.Kind == jslex.TokIdent && (word == "import" || word == "export") && (i == 0 || tokens[i-1].Text(code) != ".") {
			if i+1 >= len(tokens) {
				return nil
			}
			next := tokens[i+1].Text(code)
			if next == "(" || next == "." {
				continue
			}
			if word == "export" && next != "{" && next != "*" {
				return nil
			}
			j := i + 1
			nested := 0
			for ; j < len(tokens); j++ {
				v := tokens[j].Text(code)
				if v == "{" {
					nested++
				}
				if v == "}" {
					nested--
				}
				if v == ";" && nested == 0 {
					break
				}
			}
			if j == len(tokens) {
				return nil
			}
			end := tokens[j].End
			if word == "import" {
				imports.Write(code[t.Start:end])
				imports.WriteByte('\n')
			} else {
				for k := i + 1; k < j; k++ {
					if tokens[k].Kind == jslex.TokIdent && tokens[k].Text(code) == "from" && k+1 < j && tokens[k+1].Kind == jslex.TokString {
						imports.WriteString("import ")
						imports.WriteString(tokens[k+1].Text(code))
						imports.WriteString(";\n")
						break
					}
				}
			}
			for k := t.Start; k < end; k++ {
				if masked[k] != '\n' && masked[k] != '\r' {
					masked[k] = ' '
				}
			}
			i = j
			continue
		}
		if t.Kind == jslex.TokPunct {
			switch word {
			case "{", "(", "[":
				depth++
			case "}", ")", "]":
				depth--
			}
		}
	}
	if depth != 0 {
		return nil
	}
	name := "__basecrawlerStaticModule"
	for strings.Contains(string(code), name) {
		name += "_"
	}
	wrapped := imports.String() + "\nasync function " + name + "(){\n" + string(masked) + "\n}"
	result := api.Transform(wrapped, api.TransformOptions{Loader: api.LoaderJS, Format: api.FormatCommonJS, Target: api.ES2017, Platform: api.PlatformBrowser, MinifyWhitespace: true, TreeShaking: api.TreeShakingFalse, Supported: map[string]bool{"dynamic-import": false}})
	if len(result.Errors) > 0 {
		return nil
	}
	return result.Code
}
