package goja

import (
	"strings"
	"testing"
)

func TestJQueryKnownQueryContract(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{`$.get('/service/list',{page:3,filter:'a b'});`, `/service/list?page=3&filter=a+b`},
		{`jQuery.getJSON('/service/list?sort=new',{page:3});`, `/service/list?sort=new&page=3`},
		{`$.ajax({url:'/service/list',data:{page:3},method:'GET'});`, `/service/list?page=3`},
		{`const page=3;$.get('/service/list',{page});`, `/service/list?page=3`},
		{`const empty=null;$.get('/service/list',{empty,active:false,text:'~!*()&'});`, `/service/list?empty=&active=false&text=~!*()%26`},
	} {
		rows, err := Extract([]byte(tc.src))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, r := range rows {
			if r.URL == tc.want && r.Method == "GET" {
				found = true
			}
		}
		if !found {
			t.Fatalf("src=%s missing=%s rows=%+v", tc.src, tc.want, rows)
		}
	}
}

func TestJQueryUnknownQueryNotGuessed(t *testing.T) {
	for _, src := range []string{
		`function load(page){$.get('/service/list',{page});}`,
		`let page=3;page=unknown;$.get('/service/list',{page});`,
		`const data={page:3};change(data);$.get('/service/list',data);`,
		`$.get('/service/list',{page:unknown,filter:'known'});`,
		`$.get('/service/list',{page:()=>3});`,
		`$.ajaxSetup({processData:false});$.get('/service/list',{page:3});`,
		`function f($){$.get('/service/list',{page:3});}`,
		`Object.assign($,{param:custom});$.get('/service/list',{page:3});`,
	} {
		rows, err := Extract([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if strings.HasPrefix(r.URL, "/service/list?") {
				t.Fatalf("invented contract src=%s request=%+v", src, r)
			}
		}
	}
}

func TestJQueryWrapperRejectsUnprovenFlow(t *testing.T) {
	for _, src := range []string{
		`var cursor=4;function load(value){$.get('/service/list',{page:value});}unknown();load(cursor);`,
		`var cursor=4;function load(value){value=unknown;$.get('/service/list',{page:value});}load(cursor);`,
		`var cursor=4;function load(value){$.get('/service/list',{page:value});}if(unknown){cursor=9;}load(cursor);`,
		`function load(value){function inner(value){$.get('/service/list',{page:value});}}load(4);`,
		`function load(value){if(value){$.get('/service/list',{page:value});}}load(false);`,
		`function load(value){for(let n=0;n<unknown;n++){$.get('/service/list',{page:value});}}load(4);`,
		`function load(value){value&&$.get('/service/list',{page:value});}load(false);`,
		`function load(value){return;$.get('/service/list',{page:value});}load(4);`,
		`function load(value){eval('value=9');$.get('/service/list',{page:value});}load(4);`,
		`let cursor=4;function load(value){$.get('/service/list',{page:value});}window.addEventListener('scroll',()=>{if(document.documentElement.scrollHeight-innerHeight<=scrollY){cursor++;load(cursor);}});`,
		`let cursor=4;function load(value){$.get('/service/list',{page:value});}$.getJSON('/state').done(data=>{if(data.has_next){cursor++;load(cursor);}});`,
	} {
		rows, err := Extract([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if strings.HasPrefix(r.URL, "/service/list?") {
				t.Fatalf("invented flow src=%s rows=%+v", src, rows)
			}
		}
	}
}

func TestJQueryWrapperDoesNotSerializeLiteralTwice(t *testing.T) {
	rows, err := Extract([]byte(`function load(page){$.get('/service/list',{page:3});}load(4);`))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if strings.Count(r.URL, "page=") > 1 {
			t.Fatalf("duplicated serialization: %+v", rows)
		}
	}
}

func TestJQueryMethodOverridesLegacyType(t *testing.T) {
	rows, err := Extract([]byte(`$.ajax({url:'/service/write',type:'GET',method:'POST',data:{page:3}});`))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		if r.Evidence == "request-call" {
			found = r.Method == "POST" && r.URL == "/service/write" && len(r.BodyParams) == 1
		}
	}
	if !found {
		t.Fatalf("wrong request method: %+v", rows)
	}
}

func TestJQueryUnknownMethodNeverDefaultsToGET(t *testing.T) {
	rows, err := Extract([]byte(`$.ajax({url:'/service/uncertain?page=99',method:unknown,type:'GET',data:{page:3}});`))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Method != "" || strings.Contains(r.URL, "page=3") {
			t.Fatalf("invented method: %+v", rows)
		}
	}
}

func TestJQueryWrapperUsesProvenInitialCall(t *testing.T) {
	src := []byte(`$(function(){var cursor=4;function load(value){$.get('/service/list',{page:value});}load(cursor);$(window).on('scroll',function(){cursor+=1;load(cursor);});});`)
	rows, err := Extract(src)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		if r.URL == "/service/list?page=4" && r.Method == "GET" && r.Conditional {
			found = true
		}
		if strings.Contains(r.URL, "page=5") {
			t.Fatalf("guessed event state: %+v", rows)
		}
	}
	if !found {
		t.Fatalf("missing initial contract: %+v", rows)
	}
}
