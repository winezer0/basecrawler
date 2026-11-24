package jsast

import "testing"

func TestAutoOnlyPrunesProvenBranches(t *testing.T) {
	for _, tc := range []struct {
		name, src       string
		absent, present []string
	}{
		{"literal", `if(false){fetch("/api/dead")}else{fetch("/api/live")}`, []string{"/api/dead"}, []string{"/api/live"}},
		{"unicode", `const label="中文"; const mode="on"; if(mode==="off"){fetch("/api/dead")}else{fetch("/api/live")}`, []string{"/api/dead"}, []string{"/api/live"}},
		{"unknown", `function run(mode){if(mode==="off"){fetch("/api/a")}else{fetch("/api/b")}}`, nil, []string{"/api/a", "/api/b"}},
		{"shadow", `const mode="off"; function run(mode){if(mode==="off"){fetch("/api/a")}else{fetch("/api/b")}}`, nil, []string{"/api/a", "/api/b"}},
		{"destructure", `const mode="off"; function run(input){const {mode}=input;if(mode==="off"){fetch("/api/a")}else{fetch("/api/b")}}`, nil, []string{"/api/a", "/api/b"}},
		{"write", `let mode="off"; function change(){mode="on"};if(mode==="off"){fetch("/api/a")}else{fetch("/api/b")}`, nil, []string{"/api/a", "/api/b"}},
		{"same-url", `if(false){fetch("/api/live")} fetch("/api/live");`, nil, []string{"/api/live"}},
		{"module-fallback", `export function run(mode){if(mode){fetch("/api/a")}else{fetch("/api/b")}}`, nil, []string{"/api/a", "/api/b"}},
		{"empty", "", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, ok := Auto(tc.src)
			if !ok {
				t.Fatal("parse failed")
			}
			found := map[string]bool{}
			for _, r := range rows {
				found[r.Raw] = true
			}
			for _, u := range tc.absent {
				if found[u] {
					t.Errorf("unreachable request retained: %s", u)
				}
			}
			for _, u := range tc.present {
				if !found[u] {
					t.Errorf("possible request lost: %s; %+v", u, rows)
				}
			}
		})
	}
}

func TestConfigurationAndDataEvidenceSurvivesBothEngines(t *testing.T) {
	for _, engine := range autoChain {
		rows, ok := Adapt([]Engine{engine})(`const config={path:"/assets/image",loader:"default"};const names=["/internal/layout"];fetch("/api/actual")`)
		if !ok {
			t.Fatal(engine.Name)
		}
		found := map[string]string{}
		for _, r := range rows {
			found[r.Raw] = r.Evidence
		}
		for u, evidence := range map[string]string{"/assets/image": "configuration-path", "/internal/layout": "data-literal", "/api/actual": "request-call"} {
			if found[u] != evidence {
				t.Errorf("%s: %s evidence=%s want=%s", engine.Name, u, found[u], evidence)
			}
		}
	}
}
