package parse

import (
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestParseDOMEventsOwnsActiveDocumentValues(t *testing.T) {
	page := `<button class="filter" id="blue">Blue</button>
	<template><button class="filter" id="inert">Inert</button></template>
	<button class="filter" id="disabled" disabled>Disabled</button>
	<button class="filter" id="hidden" hidden>Hidden</button>
	<button class="filter" id="inert" inert>Inert</button>
	<button class="filter" id="one" id="ambiguous">Duplicate attribute</button>
	<script type="application/json">{"script":"broken"}</script>
	<script>$("button.filter").click(function(e){var item=$(e.currentTarget).attr("id");$.ajax({method:"GET",url:document.location.pathname,data:{item:item}});});</script>`
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse("https://example.test/items/?old=query")
	requests, err := ParseDOMEvents(doc, u)
	if err != nil || len(requests) != 2 {
		t.Fatalf("requests %v, error %v", requests, err)
	}
	request := requests[0]
	if request.Raw != "https://example.test/items/?item=blue" || request.Method != "GET" || !request.Conditional || request.Source != "js-ast:goja:dom-event" {
		t.Fatalf("wrong document contract: %+v", request)
	}
	// The HTML parser, like the browser, keeps the first duplicate attribute.
	if requests[1].Raw != "https://example.test/items/?item=one" {
		t.Fatalf("duplicate HTML attributes changed ownership: %+v", requests[1])
	}
}
