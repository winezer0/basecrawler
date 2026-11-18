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
	_, err = ExtractByExec([]byte(`throw new Error("genuine error"); export const routes=[];`), ExecOptions{})
	if err == nil || !strings.Contains(err.Error(), "genuine error") {
		t.Fatalf("hidden runtime error: %v", err)
	}
}
