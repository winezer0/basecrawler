package routeexec

import (
	"strings"
	"testing"
)

func TestComputedStyleCascadeAndLiveMutations(t *testing.T) {
	html := []byte(`<style>@layer base,utilities;@layer base{#box{animation-name:base!important;display:block}}@layer utilities{#box{animation-name:later!important;display:flex}}.chosen{--motion:slide .2s forwards;animation:var(--motion)} @media (width < 768px){.chosen{display:none}} #container{visibility:hidden}</style><div id="container"><div id="box" class="chosen" style="display:grid"></div></div>`)
	src := []byte(`export const routes=[];const box=document.getElementById("box"),style=getComputedStyle(box);if(style.animationName!=="base"||style.display!=="grid"||style.visibility!=="hidden")throw Error("cascade "+style.animationName+" "+style.display+" "+style.visibility);box.style.setProperty("animation-name","inline","important");if(style.animationName!=="inline")throw Error("live inline");box.style.removeProperty("animation-name");if(style.animationName!=="base")throw Error("remove inline");box.setAttribute("style","animation-name:attribute!important");if(style.getPropertyValue("animation-name")!=="attribute")throw Error("attribute live");fetch("/verified");`)
	got, err := ExtractByExec(src, ExecOptions{DocumentHTML: html})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestComputedStyleNthFormulasAndMutationInvalidation(t *testing.T) {
	html := []byte(`<style>#group>div:nth-child(-n + 2){opacity:.5}#group>div:nth-child(2n+1 of .selected){visibility:hidden}#group>div:nth-last-of-type(1){position:relative}</style><main id="group"><div id="first" class="selected"></div><div id="second"></div><div id="last" class="selected"></div></main>`)
	js := []byte(`export const routes=[];const first=document.getElementById('first'),second=document.getElementById('second'),last=document.getElementById('last');if(getComputedStyle(first).opacity!=='.5'||getComputedStyle(first).visibility!=='hidden'||getComputedStyle(last).visibility!=='visible'||getComputedStyle(last).position!=='relative')throw Error('nth selectors');first.remove();if(getComputedStyle(last).opacity!=='.5'||getComputedStyle(last).visibility!=='hidden')throw Error('mutation invalidation');fetch('/nth');`)
	got, err := ExtractByExec(js, ExecOptions{DocumentHTML: html})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestComputedStyleSelectorsVariablesAndMedia(t *testing.T) {
	html := []byte(`<style>:root{--motion:slide .2s forwards}.unused:unsupported{display:none}.parent > .chosen:is([data-state=open],.other){animation:var(--motion);display:grid}.parent .chosen:not(.excluded){visibility:hidden}@media (width < 768px){.chosen{display:none}}.chosen{&[data-state=open]{animation-fill-mode:both}}</style><div class="parent"><div id="box" class="chosen" data-state="open"></div></div>`)
	src := []byte(`export const routes=[];const box=document.getElementById("box"),style=getComputedStyle(box);if(style.animationName!=="slide"||style.animationDuration!==".2s"||style.animationFillMode!=="forwards"||style.display!=="grid"||style.visibility!=="hidden")throw Error([style.animationName,style.animationDuration,style.animationFillMode,style.display,style.visibility].join(","));fetch("/selector-verified");`)
	got, err := ExtractByExec(src, ExecOptions{DocumentHTML: html})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestComputedStyleMissingAndUnsupportedRemainExplicit(t *testing.T) {
	for _, test := range []struct{ html, js, want string }{
		{`<link rel="stylesheet" href="/missing.css"><div id="box"></div>`, `getComputedStyle(document.getElementById("box")).animationName`, "stylesheet dependency unavailable"},
		{`<style>.chosen:unsupported{display:none}</style><div id="box" class="chosen"></div>`, `getComputedStyle(document.getElementById("box")).display`, "pseudo-class unsupported"},
		{`<style>@container size(width > 2px){.chosen{display:none}}</style><div id="box" class="chosen"></div>`, `getComputedStyle(document.getElementById("box")).display`, "container query"},
		{`<div id="box"></div>`, `getComputedStyle(document.getElementById("box")).width`, "property width"},
		{`<div id="box" style="width:100px"></div>`, `getComputedStyle(document.getElementById("box")).width`, "layout resolution width"},
		{`<style>@property --motion{syntax:"*";inherits:false;initial-value:none}.chosen{animation:var(--motion)}</style><div id="box" class="chosen"></div>`, `getComputedStyle(document.getElementById("box")).animationName`, "registered custom property"},
	} {
		_, err := ExtractByExec([]byte(`export const routes=[];`+test.js), ExecOptions{DocumentHTML: []byte(test.html), DocumentURL: "https://example.test/"})
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("wanted %q got %v", test.want, err)
		}
	}
}

func TestComputedStyleInactiveMediaDoesNotEvaluateSelectors(t *testing.T) {
	html := []byte(`<style>@media print{.chosen:unsupported{display:none}}@media (width > 1rem){.absent{display:none}}.chosen{animation-name:"var(--literal)"}</style><div id="box" class="chosen"></div>`)
	src := []byte(`export const routes=[];const style=getComputedStyle(document.getElementById("box"));if(style.display!=="block"||style.animationName!=='"var(--literal)"')throw Error("inactive media or quoted variable");fetch("/inactive-media");`)
	got, err := ExtractByExec(src, ExecOptions{DocumentHTML: html})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestComputedStyleObservedExternalSheet(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];if(getComputedStyle(document.getElementById("box")).animationName!=="observed")throw Error("sheet");fetch("/observed");`), ExecOptions{DocumentHTML: []byte(`<link rel="stylesheet" href="/style.css"><div id="box" class="chosen"></div>`), DocumentURL: "https://example.test/", Stylesheets: map[string][]byte{"https://example.test/style.css": []byte(`.chosen{animation:observed 200ms both}`)}})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestComputedStyleEscapedSelectorsAndNestedGroups(t *testing.T) {
	html := []byte(`<style>.parent{& > .chosen, & > .second{display:grid}[data-key="&"]{visibility:hidden}}.\31 23{animation-name:escaped}.chosen{animation-name:var(--missing,fallback)}</style><div class="parent"><div id="box" class="123 chosen"></div></div><div id="outside" class="second"></div>`)
	src := []byte(`export const routes=[];const box=document.getElementById("box"),style=getComputedStyle(box);if(style.display!=="grid"||style.animationName!=="fallback"||getComputedStyle(document.getElementById("outside")).display!=="block")throw Error("nesting or escape");box.classList.remove("chosen");if(style.animationName!=="escaped")throw Error("hex escape");fetch("/nested");`)
	got, err := ExtractByExec(src, ExecOptions{DocumentHTML: html})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}
