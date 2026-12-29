package goja

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestStaticJSONBodyLiteralContracts(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"object", `JSON.stringify({query:'blue'})`, `{"query":"blue"}`},
		{"nested", `JSON.stringify({enabled:true,list:[null,-2,0,2.5,"green"],nested:{count:3}})`, `{"enabled":true,"list":[null,-2,0,2.5,"green"],"nested":{"count":3}}`},
		{"string", `' {"query":"blue"} '`, ` {"query":"blue"} `},
		{"empty", `JSON.stringify({})`, `{}`},
		{"number", `JSON.stringify(-0)`, `0`},
		{"null", `JSON.stringify(null)`, `null`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := Extract([]byte(`fetch('/submit',{method:'POST',headers:{'Content-Type':'application/json'},body:` + tc.body + `});`))
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, r := range rows {
				if r.URL != "/submit" || r.Method != "POST" {
					continue
				}
				found = true
				if r.StaticRequestBody == nil || r.Evidence != "request-call" {
					t.Fatalf("missing static contract: %+v", r)
				}
				var got, want any
				if json.Unmarshal([]byte(*r.StaticRequestBody), &got) != nil || json.Unmarshal([]byte(tc.want), &want) != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("body=%s want=%s", *r.StaticRequestBody, tc.want)
				}
			}
			if !found {
				t.Fatal("missing interface")
			}
		})
	}
}

func TestStaticJSONBodyRejectsUnknownAndCustomSerialization(t *testing.T) {
	for name, source := range map[string]string{
		"unknown field":      `fetch('/submit',{method:'POST',body:JSON.stringify({query:input})});`,
		"partial object":     `fetch('/submit',{method:'POST',body:JSON.stringify({known:'yes',unknown:input})});`,
		"getter":             `fetch('/submit',{method:'POST',body:JSON.stringify({get query(){return 'blue'}})});`,
		"computed":           `fetch('/submit',{method:'POST',body:JSON.stringify({['query']:'blue'})});`,
		"spread":             `fetch('/submit',{method:'POST',body:JSON.stringify({...input,query:'blue'})});`,
		"alias":              `const body={query:'blue'};fetch('/submit',{method:'POST',body:JSON.stringify(body)});`,
		"shorthand":          `const query='blue';fetch('/submit',{method:'POST',body:JSON.stringify({query})});`,
		"custom replacer":    `fetch('/submit',{method:'POST',body:JSON.stringify({query:'blue'},replacer)});`,
		"shadow":             `function f(JSON){fetch('/submit',{method:'POST',body:JSON.stringify({query:'blue'})})}`,
		"replacement":        `JSON.stringify=custom;fetch('/submit',{method:'POST',body:JSON.stringify({query:'blue'})});`,
		"global replacement": `globalThis['JSON']={stringify:custom};fetch('/submit',{method:'POST',body:JSON.stringify({query:'blue'})});`,
		"escape":             `modify(JSON);fetch('/submit',{method:'POST',body:JSON.stringify({query:'blue'})});`,
		"toJSON":             `fetch('/submit',{method:'POST',body:JSON.stringify({toJSON(){return 'changed'},query:'blue'})});`,
		"prototype":          `Object.prototype.toJSON=custom;fetch('/submit',{method:'POST',body:JSON.stringify({query:'blue'})});`,
		"proto setter":       `fetch('/submit',{method:'POST',body:JSON.stringify({__proto__:null,query:'blue'})});`,
		"duplicate key":      `fetch('/submit',{method:'POST',body:JSON.stringify({query:'blue',query:'green'})});`,
		"duplicate body":     `fetch('/submit',{method:'POST',body:JSON.stringify({query:'blue'}),body:unknown});`,
		"header side effect": `fetch('/submit',{method:'POST',headers:modifyJSON(),body:JSON.stringify({query:'blue'})});`,
		"unknown body":       `fetch('/submit',{method:'POST',body:buildBody()});`,
		"raw object":         `fetch('/submit',{method:'POST',body:{query:'blue'}});`,
		"GET body":           `fetch('/submit',{method:'GET',body:JSON.stringify({query:'blue'})});`,
	} {
		t.Run(name, func(t *testing.T) {
			rows, _ := Extract([]byte(source))
			for _, r := range rows {
				if r.StaticRequestBody != nil {
					t.Fatalf("unproven body reported: %+v", r)
				}
			}
		})
	}
}

func TestStaticJSONBodyBudgetsAndDistinctValues(t *testing.T) {
	large := strings.Repeat("x", maxStaticJSONBody+1)
	rows, err := Extract([]byte(fmt.Sprintf(`fetch('/large',{method:'POST',body:JSON.stringify({value:%q})});`, large)))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.StaticRequestBody != nil {
			t.Fatal("oversized static body retained")
		}
	}
	var source strings.Builder
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&source, `fetch('/bounded',{method:'POST',body:JSON.stringify({index:%d,value:%q})});`, i, strings.Repeat("x", 40000))
	}
	rows, err = Extract([]byte(source.String()))
	if err != nil {
		t.Fatal(err)
	}
	total, bodies := 0, 0
	for _, r := range rows {
		if r.StaticRequestBody != nil {
			total += len(*r.StaticRequestBody)
			bodies++
		}
	}
	if total > maxStaticJSONTotal || bodies != 6 {
		t.Fatalf("retained=%d bodies=%d", total, bodies)
	}
}
