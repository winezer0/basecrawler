package routeexec

import "testing"

func TestInitializationWebAPIsPreserveActualValues(t *testing.T) {
	src := `const bytes=new TextEncoder().encode("é😀");if(bytes.length!==6||bytes[0]!==195||bytes[5]!==128)throw Error("incorrect UTF-8");
if(new TextDecoder().decode(bytes)!=="é😀")throw Error("UTF-8 decode failed");
let fatal=false;try{new TextDecoder("utf-8",{fatal:true}).decode(new Uint8Array([255]))}catch(e){fatal=true}if(!fatal)throw Error("invalid UTF-8 accepted");
const target=new EventTarget();let n=0;function on(e){n++;e.preventDefault()}target.addEventListener("go",on,{once:true});
if(target.dispatchEvent(new Event("go",{cancelable:true}))!==false)throw Error("cancel failed");target.dispatchEvent(new Event("go"));if(n!==1)throw Error("once failed");
export const routes=[];queueMicrotask(()=>routes.push({path:"/utf8-"+bytes.length}));`
	got, err := ExtractByExec([]byte(src), ExecOptions{})
	if err != nil || len(got.Routes) != 1 || got.Routes[0].Path != "/utf8-6" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestBoundedPerformanceAPIProvidesRealMarkAndMeasureSemantics(t *testing.T) {
	src := `export const routes=[];const before=performance.now();performance.mark("boot");const after=performance.now();const measure=performance.measure("startup","boot");if(!Number.isFinite(before)||after<before||measure.duration<0||performance.getEntriesByName("boot","mark").length!==1)throw Error("invalid performance semantics");performance.clearMarks("boot");if(performance.getEntriesByType("mark").length!==0)throw Error("clearMarks failed");routes.push({path:"/performance-ready"});`
	got, err := ExtractByExec([]byte(src), ExecOptions{})
	if err != nil || len(got.Routes) != 1 || got.Routes[0].Path != "/performance-ready" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestConsoleOutputIsAvailableDuringRouteExtraction(t *testing.T) {
	src := `console.log("boot");console.warn("optional warning");console.time("startup");console.timeEnd("startup");export const routes=[{path:"/console-ready"}];`
	got, err := ExtractByExec([]byte(src), ExecOptions{})
	if err != nil || len(got.Routes) != 1 || got.Routes[0].Path != "/console-ready" {
		t.Fatalf("console calls should not stop route extraction: routes=%+v err=%v", got.Routes, err)
	}
}
