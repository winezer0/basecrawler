package routeexec

import (
	"strings"
	"testing"
)

func TestAsyncGeneratorModuleStillRecoversRoutes(t *testing.T) {
	for _, prefix := range []string{"/billing", "/different/deployment"} {
		src := `export async function* stream(){yield "x";} export const routes=[{path:"` + prefix + `"}];`
		got, err := ExtractByExec([]byte(src), ExecOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Routes) != 1 || got.Routes[0].Path != prefix {
			t.Fatalf("lost routes: %+v", got)
		}
	}
}

func TestLanguageEnvironmentAndGenuineExecutionError(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[{path:"/"+navigator.language.toLowerCase()}];`), ExecOptions{})
	if err != nil || len(got.Routes) != 1 || got.Routes[0].Path != "/en-us" {
		t.Fatalf("%+v %v", got, err)
	}
	partial, err := ExtractByExec([]byte(`import { value } from "./dependency.js"; export const routes=[{path:"/before-error"}]; throw new Error("genuine error");`), ExecOptions{})
	if err == nil || !strings.Contains(err.Error(), "genuine error") {
		t.Fatalf("hidden runtime error: %v", err)
	}
	if len(partial.Routes) != 1 || partial.Routes[0].Path != "/before-error" {
		t.Fatalf("runtime error discarded earlier routes: %+v", partial)
	}
	if len(partial.Chunks) != 1 || partial.Chunks[0].Path != "./dependency.js" {
		t.Fatalf("runtime error discarded earlier imports: %+v", partial)
	}
}
