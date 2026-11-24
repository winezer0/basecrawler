package goja

import "testing"

func TestLexicalConstantsStayInTheirScopes(t *testing.T) {
	for _, src := range []string{
		`function a(){const name="wrong";fetch("/api/"+name)} function b(){fetch("/api/"+name)}`,
		`const name="wrong"; function b(){fetch("/api/"+name);var name;}`,
		`const name="wrong"; function b(){const {name}=input;fetch("/api/"+name)}`,
		`const name="wrong"; for(let name of input){fetch("/api/"+name)}`,
		`const name="wrong"; try{run()}catch(name){fetch("/api/"+name)}`,
	} {
		rows, err := Extract([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		// The first example has one legitimate use in a(), all others have none.
		count := 0
		for _, r := range rows {
			if r.URL == "/api/wrong" {
				count++
			}
		}
		want := 0
		if src[0:10] == "function a" {
			want = 1
		}
		if count != want {
			t.Errorf("scope leaked: %s: %+v", src, rows)
		}
	}
}
