package routeexec

import (
	"encoding/json"
	"errors"

	"github.com/dop251/goja"
	"github.com/winezer0/basecrawler/base"
)

var ErrMediaContext = errors.New("media query needs execution context")
var ErrMediaUnsupported = errors.New("unsupported media query")

type MediaEnvironment = base.MediaEnvironment

func installMediaEnvironment(vm *goja.Runtime, opts ExecOptions) error {
	environment := base.DefaultMediaEnvironment()
	if opts.MediaEnvironment != nil {
		environment = *opts.MediaEnvironment
	}
	if err := environment.Validate(); err != nil {
		return err
	}
	var observedError error
	_ = vm.Set("__mediaExecutionError", func() string {
		if observedError == nil {
			return ""
		}
		return observedError.Error()
	})
	_ = vm.Set("__mediaExecutionNeedsContext", func() bool { return errors.Is(observedError, ErrMediaContext) })
	_ = vm.Set("__evaluateMediaQuery", func(call goja.FunctionCall) goja.Value {
		query := call.Argument(0).String()
		matches, err := evaluateMediaQuery(query, environment)
		if err != nil {
			if observedError == nil {
				observedError = err
			}
			return vm.ToValue(map[string]any{"error": err.Error()})
		}
		return vm.ToValue(map[string]any{"matches": matches})
	})
	encoded, _ := json.Marshal(environment)
	_ = vm.Set("__declaredMediaJSON", string(encoded))
	_, err := vm.RunScript("basecrawler:media", mediaEnvironmentSrc)
	return err
}

const mediaEnvironmentSrc = `
var __declaredMedia=Object.freeze(JSON.parse(__declaredMediaJSON)),__mediaQueryCount=0;
class DeclaredMediaQueryList extends EventTarget {
  constructor(query){
    super();if(++__mediaQueryCount>2048)throw new RangeError("media query object limit");
    this.__media=String(query).trim();this.onchange=null;this.__evaluate();
  }
  __evaluate(){
    var result=__evaluateMediaQuery(this.__media);
    if(result.error){if(typeof __reportEnvironmentGap==="function")__reportEnvironmentGap("matchMedia:"+this.__media.slice(0,200),String(new Error().stack).slice(0,2048));throw new TypeError(result.error);}
    return result.matches;
  }
  get matches(){return this.__evaluate();}
  get media(){return this.__media;}
  addListener(callback){this.addEventListener("change",callback);}
  removeListener(callback){this.removeEventListener("change",callback);}
  dispatchEvent(event){var result=super.dispatchEvent(event);if(event.type==="change"&&typeof this.onchange==="function")this.onchange.call(this,event);return result;}
}
globalThis.matchMedia=window.matchMedia=self.matchMedia=function(query){return new DeclaredMediaQueryList(query);};
globalThis.MediaQueryList=window.MediaQueryList=DeclaredMediaQueryList;
for(const pair of [["innerWidth","width"],["innerHeight","height"],["devicePixelRatio","dpr"]]){
  if(__declaredMedia[pair[1]]!==undefined){Object.defineProperty(window,pair[0],{configurable:true,get:()=>__declaredMedia[pair[1]]});Object.defineProperty(globalThis,pair[0],{configurable:true,get:()=>__declaredMedia[pair[1]]});}
}
__declaredMediaJSON=null;
`
