package routeexec

import (
	"errors"
	"testing"
)

func TestObservedSVGNamespaceAndIdentity(t *testing.T) {
	html := `<svg id="outer" class="icon"><g id="group"><path id="path"></path><svg id="inner"><circle id="circle"></circle></svg></g><foreignObject><div id="html"></div></foreignObject></svg><math id="math"></math>`
	js := `export const routes=[];const outer=document.getElementById('outer'),group=document.getElementById('group'),path=document.getElementById('path'),inner=document.getElementById('inner'),circle=document.getElementById('circle');
 function check(value,message){if(!value)throw Error(message);}
 check(window.SVGElement===SVGElement&&window.HTMLElement===HTMLElement,'globals');
 check(outer instanceof SVGSVGElement&&outer instanceof SVGGraphicsElement&&outer instanceof SVGElement&&outer instanceof Element,'SVG chain');
 check(!(outer instanceof HTMLElement)&&document.getElementById('html') instanceof HTMLElement&&!(document.getElementById('math') instanceof HTMLElement),'namespace separation');
 check(path instanceof SVGGraphicsElement&&path instanceof SVGElement&&!(path instanceof SVGSVGElement),'graphics type');
 check(outer.ownerSVGElement===null&&group.ownerSVGElement===outer&&inner.ownerSVGElement===outer&&circle.ownerSVGElement===inner,'owner SVG');
 const name=outer.className;check(name instanceof SVGAnimatedString&&name===outer.className&&name.baseVal==='icon'&&name.animVal==='icon','animated class');
 name.baseVal='updated';outer.classList.add('extra');outer.classList.remove('updated');check(name.baseVal==='extra'&&outer.matches('.extra'),'class reflection');
 outer.setAttribute('class','external');check(name.baseVal==='external','live class');
 const created=document.createElementNS('http://www.w3.org/2000/svg','svg:g');check(created instanceof SVGElement&&created.prefix==='svg'&&created.localName==='g'&&created.namespaceURI==='http://www.w3.org/2000/svg','qualified name');
 check(created.cloneNode().prefix==='svg'&&created.cloneNode() instanceof SVGElement,'clone identity');
 const plain=document.createElement('svg'),none=document.createElementNS(null,'svg');check(plain instanceof HTMLElement&&!(plain instanceof SVGElement)&&none.namespaceURI===null&&!(none instanceof HTMLElement)&&!(none instanceof SVGElement),'creation namespace');
 group.innerHTML='<path id="fragment"></path>';check(group.firstChild instanceof SVGElement,'fragment SVG');
 let rejected=false;try{document.createElementNS(null,'svg:g')}catch(error){rejected=error.message==='NamespaceError'}check(rejected,'invalid namespace');
 // The reached component-library guard must also work when a ref is null.
 function isElement(node){return node instanceof HTMLElement||node instanceof SVGElement;}
 check(!isElement(null)&&isElement(path)&&isElement(document.body),'real guard');
 fetch('/'+[name.baseVal,path.localName].join('-'));
 `
	got, err := ExtractByExec([]byte(js), ExecOptions{DocumentHTML: []byte(html)})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/external-path" {
		t.Fatalf("requests=%+v err=%v", got.Requests, err)
	}
}

func TestUnsupportedSVGGeometryDoesNotInventRequests(t *testing.T) {
	for _, method := range []string{"getBBox", "getCTM", "getScreenCTM"} {
		t.Run(method, func(t *testing.T) {
			got, err := ExtractByExec([]byte(`export const routes=[];document.getElementById('path').`+method+`();fetch('/incorrect');`), ExecOptions{DocumentHTML: []byte(`<svg><path id="path" d="M0 0L10 10"></path></svg>`)})
			if !errors.Is(err, ErrExecutionPending) || len(got.Requests) != 0 {
				t.Fatalf("requests=%+v err=%v", got.Requests, err)
			}
		})
	}
}
