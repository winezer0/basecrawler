package routeexec

import (
	"fmt"
	"testing"
)

func TestFormDataUsesObservedFormAndCurrentValues(t *testing.T) {
	for _, change := range []bool{false, true} {
		source := `export const routes=[];const form=document.querySelector("#first");`
		expected := `{"query":"blue"}`
		if change {
			source += `form.querySelector("input").value="green";`
			expected = `{"query":"green"}`
		}
		source += `form.addEventListener("submit",event=>{event.preventDefault();fetch("/search",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({query:new FormData(event.target).get("query")})});});`
		got, err := ExtractByExec([]byte(source), ExecOptions{SourceURL: "https://example.test/app.js", DocumentURL: "https://example.test/", DocumentHTML: []byte(`<form id="first"><input name="query" value="blue"><button>Search</button></form><form id="second"><input name="query" value="other"><button>Other</button></form>`), ExploreInteractions: true})
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, r := range got.Requests {
			if r.Raw == "https://example.test/search" {
				count++
				if r.RequestBody == nil || *r.RequestBody != expected {
					t.Fatalf("changed=%t contract=%+v", change, r)
				}
			}
		}
		if count != 1 {
			t.Fatal(fmt.Sprintf("calls=%d: %+v", count, got.Requests))
		}
	}
}
func TestUnboundFormDoesNotInventPOST(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];const fields=new FormData(document.querySelector("form"));if(fields.get("query")!=="blue")throw Error("form read failed");`), ExecOptions{SourceURL: "https://example.test/app.js", DocumentURL: "https://example.test/", DocumentHTML: []byte(`<form><input name="query" value="blue"><button>Search</button></form>`), ExploreInteractions: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got.Requests {
		if r.Method == "POST" {
			t.Fatalf("invented POST: %+v", r)
		}
	}
}

func TestFormDataSuccessfulControls(t *testing.T) {
	source := []byte(`export const routes=[];const f=new FormData(document.querySelector("form"));const wanted=[["query","live"],["choice","on"],["query","second"],["note","text"]];if(JSON.stringify([...f])!==JSON.stringify(wanted))throw Error(JSON.stringify([...f]));`)
	_, err := ExtractByExec(source, ExecOptions{SourceURL: "https://example.test/app.js", DocumentURL: "https://example.test/", DocumentHTML: []byte(`<form><input name="query" value="live"><input name="ignored" disabled value="x"><input type="checkbox" name="unchecked"><input type="checkbox" name="choice" checked><input name="query" value="second"><textarea name="note">text</textarea><button name="submit" value="x">Send</button></form>`)})
	if err != nil {
		t.Fatal(err)
	}
}
