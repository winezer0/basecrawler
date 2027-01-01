package goja

import (
	"reflect"
	"strings"
	"testing"
)

func TestDOMEventGETContracts(t *testing.T) {
	context := DOMEventContext{PathnameURL: "https://example.test/catalog/", Select: func(selector string) []DOMEventTarget {
		if selector != ".filter" {
			return nil
		}
		return []DOMEventTarget{
			{Attributes: map[string]string{"id": "north", "data-code": "x y&z"}, Leaf: true},
			{Attributes: map[string]string{"id": "south", "data-code": "q"}, Leaf: true},
		}
	}}
	tests := []struct {
		name string
		src  string
		want []string
	}{
		{"ready and forwarding", `$(document).ready(function(){
		 $(".filter").click(function(event){var target=$(event.target);var key=target.attr("id");document.location.hash=key;load(key);return false;});
		 function load(code){showLoading();$.ajax({method:"GET",url:document.location.pathname,data:{compact:true,code:code},success:function(){}});}
		});`, []string{"https://example.test/catalog/?compact=true&code=north", "https://example.test/catalog/?compact=true&code=south"}},
		{"direct on click", `$(".filter").on("click",function(e){var code=$(e.currentTarget).attr("data-code");$.get("/query",{q:code});});`, []string{"/query?q=x+y%26z", "/query?q=q"}},
		{"this and literal header", `$(function(){$(".filter").click(function(){var code=$(this).attr("id");$.ajax({type:"GET",url:"/lookup",data:{code:code},headers:{Accept:"application/json"}});});});`, []string{"/lookup?code=north", "/lookup?code=south"}},
		{"missing selector", `$(".missing").click(function(e){var id=$(e.target).attr("id");$.get("/query",{id:id});});`, nil},
		{"missing attribute", `$(".filter").click(function(e){var id=$(e.target).attr("data-missing");$.get("/query",{id:id});});`, nil},
		{"unknown data", `$(".filter").click(function(e){var id=$(e.target).attr("id");$.get("/query",{id:id,secret:unknown});});`, nil},
		{"post excluded", `$(".filter").click(function(e){var id=$(e.target).attr("id");$.ajax({method:"POST",url:"/query",data:{id:id}});});`, nil},
		{"mutation", `$(".filter").click(function(e){var id=$(e.target).attr("id");id="invented";$.get("/query",{id:id});});`, nil},
		{"attribute setter", `$(".filter").click(function(e){$(e.target).attr("id","invented");var id=$(e.target).attr("id");$.get("/query",{id:id});});`, nil},
		{"opaque call before attribute", `$(".filter").click(function(e){mutate();var id=$(e.target).attr("id");$.get("/query",{id:id});});`, nil},
		{"unrelated event-like method", `$(".filter").click(function(e){custom.preventDefault();var id=$(e.target).attr("id");$.get("/query",{id:id});});`, nil},
		{"mutated forwarding parameter", `$(".filter").click(function(e){var id=$(e.target).attr("id");load(id);});function load(id){id="invented";$.get("/query",{id:id});}`, nil},
		{"unknown branch", `$(".filter").click(function(e){var id=$(e.target).attr("id");if(unknown){$.get("/query",{id:id});}});`, nil},
		{"early return", `$(".filter").click(function(e){return;$.get("/query",{id:"unused"});});`, nil},
		{"uninvoked registration", `function unused(){$(".filter").click(function(e){$.get("/query",{id:"unused"});});}`, nil},
		{"dead registration", `if(false){$(".filter").click(function(e){$.get("/query",{id:"unused"});});}`, nil},
		{"unknown registration branch", `if(unknown){$(".filter").click(function(e){$.get("/query",{id:"unused"});});}`, nil},
		{"zero iteration registration", `for(var i=0;i<0;i++){$(".filter").click(function(e){$.get("/query",{id:"unused"});});}`, nil},
		{"registration after return", `$(function(){return;$(".filter").click(function(e){$.get("/query",{id:"unused"});});});`, nil},
		{"duplicate option keys", `$(".filter").click(function(e){$.ajax({url:"/query",url:unknown,data:{id:"unused"}});});`, nil},
		{"changed document pathname", `document.location.pathname="/elsewhere";$(".filter").click(function(e){$.ajax({url:document.location.pathname,data:{id:"unused"}});});`, nil},
		{"shadowed jquery", `function setup($){$(".filter").click(function(e){$.get("/query",{id:"unused"});});}`, nil},
		{"changed jquery defaults", `$.ajaxSetup({type:"POST"});$(".filter").click(function(e){$.get("/query",{id:"unused"});});`, nil},
		{"unknown header", `$(".filter").click(function(e){$.ajax({url:"/query",data:{id:"unused"},headers:{Accept:unknown}});});`, nil},
		{"custom transport", `$(".filter").click(function(e){$.ajax({url:"/query",data:{id:"unused"},beforeSend:hook});});`, nil},
		{"json text is not a handler", `var docs='$(".filter").click(function(e){$.get("/query",{id:"unused"});});';`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requests, err := ExtractDOMEvents([]byte(tt.src), context)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, request := range requests {
				got = append(got, request.URL)
				if request.Method != "GET" || request.Confidence != "clue" || !request.Conditional || request.Evidence != "request-call" {
					t.Fatalf("unobserved event promoted to execution: %+v", request)
				}
				if tt.name == "this and literal header" && request.Headers["Accept"] != "application/json" {
					t.Fatalf("header lost: %+v", request)
				}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDOMEventBubblingAndBudgets(t *testing.T) {
	context := DOMEventContext{Select: func(string) []DOMEventTarget {
		return []DOMEventTarget{{Attributes: map[string]string{"id": "existing"}, Leaf: false}}
	}}
	source := `$(".filter").click(function(e){var id=$(e.target).attr("id");$.get("/query",{id:id});});`
	requests, err := ExtractDOMEvents([]byte(source), context)
	if err != nil || len(requests) != 0 {
		t.Fatalf("bubbled target was assumed to be the matching parent: %v %v", requests, err)
	}
	requests, err = ExtractDOMEvents([]byte(strings.ReplaceAll(source, "e.target", "e.currentTarget")), context)
	if err != nil || len(requests) != 1 {
		t.Fatalf("currentTarget has a known owner: %v %v", requests, err)
	}
	context.Select = func(string) []DOMEventTarget { return make([]DOMEventTarget, 65) }
	requests, err = ExtractDOMEvents([]byte(source), context)
	if err == nil || len(requests) != 0 {
		t.Fatalf("missing bounded target diagnostic: %v %v", requests, err)
	}
	_, err = ExtractDOMEvents([]byte(strings.Repeat(" ", (128<<10)+1)), context)
	if err == nil {
		t.Fatal("source budget was ignored")
	}
}

func TestDOMEventRegistrationBudget(t *testing.T) {
	selections := 0
	context := DOMEventContext{Select: func(string) []DOMEventTarget {
		selections++
		return []DOMEventTarget{{Attributes: map[string]string{"id": "known"}, Leaf: true}}
	}}
	source := strings.Repeat(`$(".filter").click(function(e){var id=$(e.target).attr("id");$.get("/query",{id:id});});`, 33)
	requests, err := ExtractDOMEvents([]byte(source), context)
	if err == nil || len(requests) != 1 || selections != 32 {
		t.Fatalf("unbounded DOM association: requests=%v err=%v selections=%d", requests, err, selections)
	}
}
