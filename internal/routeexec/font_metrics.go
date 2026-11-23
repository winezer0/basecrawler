package routeexec

import (
	"net/url"
	"strings"

	"github.com/dop251/goja"
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

type observedFontFace struct {
	Declarations []styleDeclaration
	Source       string
	Conditional  bool
}

// Decode only observed TTF/OTF bytes. No installed font is silently substituted
// for a website font; complex shaping and conditional faces stay unresolved.
func installFontMetrics(vm *goja.Runtime, opts ExecOptions, faces func() []observedFontFace) error {
	parsed := map[string]*sfnt.Font{}
	return vm.Set("__measureObservedText", func(family, text string, size float64) any {
		unknown := func(reason string) any { return map[string]any{"error": reason} }
		if len(text) > 16384 || size <= 0 || size > 4096 {
			return unknown("font measurement limit")
		}
		for _, r := range text {
			if r < 32 || r > 126 {
				return unknown("complex text shaping")
			}
		}
		// The caller disables kerning and optional ligatures; otherwise glyph sums
		// would pretend to implement OpenType shaping that is not provided here.
		family = strings.Trim(strings.TrimSpace(strings.Split(family, ",")[0]), "\"'")
		var target string
		for _, face := range faces() {
			declarations := map[string]string{}
			for _, d := range face.Declarations {
				declarations[d.Name] = d.Value
			}
			if !strings.EqualFold(strings.Trim(declarations["font-family"], "\"'"), family) {
				continue
			}
			if face.Conditional {
				return unknown("conditional font face")
			}
			for _, name := range []string{"font-weight", "font-style", "font-stretch", "unicode-range", "size-adjust", "ascent-override", "descent-override", "line-gap-override"} {
				v := declarations[name]
				if v != "" && v != "normal" && !(name == "font-weight" && v == "400") {
					return unknown("font face descriptor " + name)
				}
			}
			src := strings.TrimSpace(declarations["src"])
			if !strings.HasPrefix(strings.ToLower(src), "url(") {
				return unknown("font source selection")
			}
			// URL arguments may be quoted. Respect quotes and escapes instead of splitting
			// on a ')' inside a quoted URL. Escaped URL syntax remains explicitly pending.
			quote := byte(0)
			end := -1
			for i := 4; i < len(src); i++ {
				c := src[i]
				if c == '\\' {
					return unknown("escaped font URL")
				}
				if quote != 0 {
					if c == quote {
						quote = 0
					}
					continue
				}
				if c == '\'' || c == '"' {
					quote = c
					continue
				}
				if c == ')' {
					end = i
					break
				}
			}
			if end < 0 {
				return unknown("invalid font URL")
			}
			raw := strings.Trim(strings.TrimSpace(src[4:end]), "\"'")
			parent := face.Source
			if parent == "" {
				parent = opts.DocumentBase
			}
			if parent == "" {
				parent = opts.DocumentURL
			}
			base, err := url.Parse(parent)
			if err != nil {
				return unknown("font source base")
			}
			u, err := url.Parse(raw)
			if err != nil {
				return unknown("font source URL")
			}
			target = base.ResolveReference(u).String()
			break
		}
		if target == "" {
			return unknown("font unavailable: " + family)
		}
		key := ResponseKey("GET", target, nil)
		response, ok := opts.HTTPResponses[key]
		if !ok || response.Truncated || response.Status < 200 || response.Status >= 300 {
			if opts.OnResponseDependency != nil {
				opts.OnResponseDependency(key)
			}
			return map[string]any{"error": "font response unavailable", "dependency": target}
		}
		f := parsed[target]
		if f == nil {
			if len(response.Body) > 4<<20 {
				return unknown("font byte limit")
			}
			var err error
			f, err = sfnt.Parse(response.Body)
			if err != nil {
				return unknown("unsupported font encoding")
			}
			parsed[target] = f
		}
		var buffer sfnt.Buffer
		var width fixed.Int26_6
		ppem := fixed.Int26_6(size * 64)
		for _, r := range text {
			glyph, err := f.GlyphIndex(&buffer, r)
			if err != nil || glyph == 0 {
				return unknown("font glyph unavailable")
			}
			advance, err := f.GlyphAdvance(&buffer, glyph, ppem, font.HintingNone)
			if err != nil {
				return unknown("font advance unavailable")
			}
			width += advance
		}
		return map[string]any{"width": float64(width) / 64}
	})
}

const intrinsicTextSrc = `
function __textInputFailure(node,blockers,inputs){
 __flowStack.push({node,phase:"text metrics"});
 try{__geometryUnknown("text input: "+blockers.map(item=>item.code).join(", "),{operation:"text_measurement",inputs,blockers});}finally{__flowStack.pop();}
}
function __intrinsicText(node){
 var names=["font-family","font-size","font-weight","font-style","font-kerning","font-variant-ligatures","white-space","text-transform","letter-spacing","word-spacing","line-height"],inputs={},blockers=[];
 for(const name of names){try{inputs[name]=__geometryStyle(node,name);}catch(error){blockers.push({code:"computed_style",property:name,error:String(error).slice(0,300)});}}
 var text=node.childNodes.filter(n=>n.nodeType===3).map(n=>n.data).join("");
 if(node.children.length)blockers.push({code:"mixed_inline_formatting",children:node.children.length});
 var supported={"white-space":["normal"],"text-transform":["none"],"letter-spacing":["normal"],"word-spacing":["normal"],"font-kerning":["none"],"font-variant-ligatures":["none"],"font-weight":["normal","400"],"font-style":["normal"]};
 for(const name of Object.keys(supported))if(inputs[name]!==undefined&&!supported[name].includes(inputs[name]))blockers.push({code:name.replace(/-/g,"_"),property:name,value:inputs[name].slice(0,256),supported:supported[name]});
 if(inputs["font-size"]!==undefined&&!/^(?:0|(?:\d*\.)?\d+(?:px|rem|vw|vh))$/.test(inputs["font-size"]))blockers.push({code:"font_size_unit",property:"font-size",value:inputs["font-size"]});
 if(inputs["line-height"]==="normal")blockers.push({code:"normal_line_height",property:"line-height",value:"normal"});
 if(blockers.length)__textInputFailure(node,blockers,inputs);
 text=text.replace(/[\t\n\f\r ]+/g," ").trim();var size=__flowLength(inputs["font-size"]),maximum=0,total=0;
 for(const word of [text,...text.split(" ")]){var metrics=__measureObservedText(inputs["font-family"],word,size);if(metrics.dependency)__captureRequest("GET",metrics.dependency,undefined,"font");if(metrics.error)__textInputFailure(node,[{code:metrics.dependency?"font_response":"font_metrics",error:metrics.error,dependency:metrics.dependency||null}],inputs);if(word===text)total=metrics.width;else maximum=Math.max(maximum,metrics.width);}
 var line=inputs["line-height"],lineHeight=/^[\d.]+$/.test(line)?Number(line)*size:__flowLength(line);if(lineHeight<0)__textInputFailure(node,[{code:"negative_line_height",value:line}],inputs);
 return {minimum:Math.max(maximum,text.includes(" ")?0:total),maximum:total,lineHeight,text};
}
`
