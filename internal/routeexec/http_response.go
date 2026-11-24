package routeexec

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/dop251/goja"
)

// HTTPResponse is a complete response obtained by the caller's normal scheduler.
// The VM never performs HTTP and cannot use partial bodies as successful input.
type HTTPResponse struct {
	URL       string
	Status    int
	Headers   map[string]string
	Body      []byte
	Truncated bool
}

// ResponseKey separates method, resolved URL and authored request headers.
func ResponseKey(method, target string, headers map[string]string) string {
	h := http.Header{}
	for k, v := range headers {
		h.Set(k, v)
	}
	encoded, _ := json.Marshal(h)
	return strings.ToUpper(method) + " " + target + " " + string(encoded)
}

func installHTTPResponses(vm *goja.Runtime, opts ExecOptions) error {
	resolveKey := func(method, target string, headers map[string]string) string {
		if method != "GET" && method != "HEAD" {
			return ""
		}
		context := opts.DocumentBase
		if context == "" {
			context = opts.DocumentURL
		}
		parent, err := url.Parse(context)
		if err != nil || parent.Host == "" {
			return ""
		}
		u, err := url.Parse(target)
		if err != nil {
			return ""
		}
		u = parent.ResolveReference(u)
		u.Fragment = ""
		if u.Scheme != "http" && u.Scheme != "https" || u.User != nil {
			return ""
		}
		return ResponseKey(method, u.String(), headers)
	}
	if err := vm.Set("__awaitHTTPResponse", func(method, target string, headers map[string]string) {
		if key := resolveKey(method, target, headers); key != "" && opts.OnResponseDependency != nil {
			opts.OnResponseDependency(key)
		}
	}); err != nil {
		return err
	}
	observed := map[string]bool{}
	return vm.Set("__lookupHTTPResponse", func(method, target string, headers map[string]string) any {
		key := resolveKey(method, target, headers)
		response, ok := opts.HTTPResponses[key]
		if !ok || response.Truncated || response.Status < 200 || response.Status > 599 {
			return nil
		}
		if !observed[key] {
			observed[key] = true
			if clock := vm.Get("__timerClock"); clock != nil {
				_ = vm.Set("__timerProgressClock", clock)
			}
		}
		content := response.Body
		if method == "HEAD" || response.Status == 204 || response.Status == 205 || response.Status == 304 {
			content = nil
		}
		body := make([]int, len(content))
		for i, b := range content {
			body[i] = int(b)
		}
		return map[string]any{"url": response.URL, "status": response.Status, "headers": response.Headers, "bytes": body}
	})
}

// A closed byte stream is backed exclusively by downloaded bytes. Body readers
// share disturbance state and reject cancellation rather than inventing content.
const httpResponseSrc = `
function __downloadedResponse(input,signal){
 var bytes=new Uint8Array(input.bytes),used=false;
 var body=/^(204|205|304)$/.test(String(input.status))?null:new ReadableStream({start(controller){controller.enqueue(bytes);controller.close();}});
 function check(){if(signal&&signal.aborted)throw signal.reason;if(used||body&&body.locked)throw new TypeError("response body already used");used=true;}
 var response={url:input.url,status:input.status,statusText:"",ok:input.status>=200&&input.status<300,redirected:false,type:"basic",headers:new Headers(input.headers||{}),body:body,
  get bodyUsed(){return used||!!(body&&body.__responseDisturbed);},
  text(){return Promise.resolve().then(()=>{check();return new TextDecoder().decode(bytes);});},
  json(){return this.text().then(text=>JSON.parse(text));},
  arrayBuffer(){return Promise.resolve().then(()=>{check();return bytes.slice().buffer;});},
  clone(){if(used||body&&body.locked)throw new TypeError("response body already used");return __downloadedResponse(input,signal);}
 };
 if(body){var getReader=body.getReader.bind(body);body.getReader=function(){if(used)throw new TypeError("response body already used");var reader=getReader(),read=reader.read.bind(reader);reader.read=function(){used=true;body.__responseDisturbed=true;if(signal&&signal.aborted)return Promise.reject(signal.reason);return read();};return reader;};}
 return response;
}
`
