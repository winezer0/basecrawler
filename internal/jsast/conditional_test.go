package jsast

import "testing"

func TestConditionalRequestsAcrossEngines(t *testing.T) {
	for _, engine := range autoChain {
		t.Run(engine.Name, func(t *testing.T) {
			src := `function Probe({variant}){useEffect(()=>{async function run(){if(variant==="one"){fetch("/api/first")}else if(variant==="two"){fetch("/api/second")}else if(variant==="three"){const node=document.querySelector("svg");if(node instanceof SVGElement && node.className.baseVal==="probe")fetch("/api/third")}else{fetch("/api/last")}}run()},[variant])}`
			rows, ok := Adapt([]Engine{engine})(src)
			if !ok {
				t.Fatal("parse")
			}
			count := 0
			for _, r := range rows {
				if r.Evidence == "request-call" {
					count++
					if !r.Conditional {
						t.Errorf("unguarded request: %+v", r)
					}
				}
			}
			if count != 4 {
				t.Errorf("missing request candidates: %+v", rows)
			}
		})
	}
}

func TestConditionalMetadataPreservesURLCertainty(t *testing.T) {
	for _, engine := range autoChain {
		t.Run(engine.Name, func(t *testing.T) {
			for _, tc := range []struct {
				name, src   string
				conditional bool
			}{
				{"if", `function run(input){if(input)fetch("/api/endpoint")}`, true},
				{"else", `function run(input){if(input)noop();else fetch("/api/endpoint")}`, true},
				{"ternary", `const result=input?fetch("/api/endpoint"):null`, true},
				{"and", `input&&fetch("/api/endpoint")`, true},
				{"or", `input||fetch("/api/endpoint")`, true},
				{"known", `if(true)fetch("/api/endpoint")`, false},
				{"unconditional", `fetch("/api/endpoint")`, false},
				{"inline-event", `jsx("button",{onClick:()=>fetch("/api/endpoint")})`, true},
				{"named-event", `const handle=()=>fetch("/api/endpoint");jsx("button",{onClick:handle})`, true},
				{"declared-event", `function handle(){fetch("/api/endpoint")}jsx("button",{onClick:handle})`, true},
				{"listener", `node.addEventListener("click",()=>fetch("/api/endpoint"))`, true},
				{"property", `node.onclick=()=>fetch("/api/endpoint")`, true},
				{"ordinary-property", `const options={online:()=>fetch("/api/endpoint")}`, false},
			} {
				t.Run(tc.name, func(t *testing.T) {
					rows, ok := Adapt([]Engine{engine})(tc.src)
					if !ok {
						t.Fatal("parse failed")
					}
					found := false
					for _, r := range rows {
						if r.Raw == "/api/endpoint" && r.Evidence == "request-call" {
							found = true
							if r.Conditional != tc.conditional || r.Confidence != "certain" {
								t.Errorf("lost execution dependency or URL certainty: %+v", r)
							}
						}
					}
					if !found {
						t.Fatalf("candidate was removed: %+v", rows)
					}
				})
			}
		})
	}
}
func TestESMJSXEventRequestIsRetainedAsConditional(t *testing.T) {
	rows, ok := Auto(`export default function Card(){return <button onClick={()=>fetch("/api/endpoint")}>Go</button>}`)
	if !ok {
		t.Fatal("parse failed")
	}
	for _, r := range rows {
		if r.Raw == "/api/endpoint" && r.Evidence == "request-call" {
			if !r.Conditional {
				t.Errorf("event context lost: %+v", r)
			}
			return
		}
	}
	t.Fatal("event target lost")
}
func TestUnconditionalOccurrencePromotesConditionalDuplicate(t *testing.T) {
	for _, engine := range autoChain {
		rows, ok := Adapt([]Engine{engine})(`function run(input){if(input)fetch("/api/endpoint")}fetch("/api/endpoint")`)
		if !ok {
			t.Fatal("parse failed")
		}
		for _, r := range rows {
			if r.Raw == "/api/endpoint" && r.Evidence == "request-call" && r.Conditional {
				t.Errorf("%s: unconditional occurrence hidden: %+v", engine.Name, rows)
			}
		}
	}
}
