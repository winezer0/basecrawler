package routeexec

import (
	"encoding/json"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestTemplateDOMMatchesNativeBrowser(t *testing.T) {
	body, err := os.ReadFile("testdata/template_probe.html")
	if err != nil {
		t.Fatal(err)
	}
	probe, err := os.ReadFile("testdata/template_probe.js")
	if err != nil {
		t.Fatal(err)
	}
	expected, err := os.ReadFile("testdata/template_probe.expected.json")
	if err != nil {
		t.Fatal(err)
	}
	source := `export const routes=[];const facts=` + string(probe) + `(document);fetch('/template-proof?facts='+encodeURIComponent(JSON.stringify(facts)));`
	got, err := ExtractByExec([]byte(source), ExecOptions{DocumentURL: "https://example.test/app/", DocumentHTML: body})
	if err != nil || len(got.Requests) != 1 {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
	u, err := url.Parse(got.Requests[0].Raw)
	if err != nil || u.Path != "/template-proof" {
		t.Fatalf("request=%+v err=%v", got.Requests, err)
	}
	var want, actual map[string]any
	if err := json.Unmarshal(expected, &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(u.Query().Get("facts")), &actual); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(actual, want) {
		t.Fatalf("native=%s\nactual=%s", expected, u.Query().Get("facts"))
	}
}

func TestTemplateResourcesStayInert(t *testing.T) {
	code := `export const routes=[];
const template=document.createElement('template');
template.innerHTML='<img src="/inert-image"><iframe src="/inert-frame"></iframe><script>fetch("/inert-script")</script>';
document.body.appendChild(template);
const copy=template.cloneNode(true), imported=document.importNode(template.content,true);
if(copy.content.childNodes.length!==3||imported.childNodes.length!==3)throw Error('content lost');`
	got, err := ExtractByExec([]byte(code), ExecOptions{DocumentHTML: []byte(`<main></main>`), ExploreInteractions: true})
	if err != nil || len(got.Requests) != 0 {
		t.Fatalf("inert content initiated requests: %+v err=%v", got.Requests, err)
	}
}

func TestTemplateHostCannotEnterItsOwnContent(t *testing.T) {
	code := `export const routes=[];const template=document.createElement('template');
template.innerHTML='<b>Retain</b>';let rejected=false;
try{template.content.appendChild(template)}catch(error){rejected=error.message==='HierarchyRequestError'}
if(!rejected||template.content.childNodes.length!==1||template.parentNode!==null)throw Error('host cycle');`
	got, err := ExtractByExec([]byte(code), ExecOptions{DocumentHTML: []byte(`<main></main>`)})
	if err != nil || len(got.Requests) != 0 {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestTemplateCloneKeepsNodeBudget(t *testing.T) {
	code := `export const routes=[];const template=document.createElement('template');
template.innerHTML='<b>Bounded</b>';for(let i=0;i<22000;i++)template.cloneNode(true);`
	got, err := ExtractByExec([]byte(code), ExecOptions{DocumentHTML: []byte(`<main></main>`)})
	if err == nil || !strings.Contains(err.Error(), "DOM node limit") || len(got.Requests) != 0 {
		t.Fatalf("clone escaped node budget: requests=%+v err=%v", got.Requests, err)
	}
}
