package routeexec

// Namespace-specific interfaces preserve actual element identity. Graphics
// measurements remain unknown until backed by a real SVG geometry solver.
const svgElementsSrc = `
class DOMHTMLElement extends DOMElement {constructor(name,owner){super(name,owner,"http://www.w3.org/1999/xhtml");}}
class DOMSVGAnimatedString {
 constructor(element,attribute){this.__element=element;this.__attribute=attribute;}
 get baseVal(){return this.__element.getAttribute(this.__attribute)||"";}
 set baseVal(value){this.__element.setAttribute(this.__attribute,value);}
 get animVal(){return this.baseVal;}
}
class DOMSVGElement extends DOMElement {
 constructor(name,owner){super(name,owner,"http://www.w3.org/2000/svg");this.__svgClassName=new DOMSVGAnimatedString(this,"class");}
 get className(){return this.__svgClassName;}
 get ownerSVGElement(){for(var node=this.parentElement;node;node=node.parentElement)if(node instanceof DOMSVGSVGElement)return node;return null;}
}
class DOMSVGGraphicsElement extends DOMSVGElement {
 __unknownGeometry(method){__flowStack.push({node:this,phase:"SVG geometry"});try{return __geometryUnknown("SVG geometry "+method,{operation:"svg_geometry",method});}finally{__flowStack.pop();}}
 getBBox(){return this.__unknownGeometry("getBBox");}
 getCTM(){return this.__unknownGeometry("getCTM");}
 getScreenCTM(){return this.__unknownGeometry("getScreenCTM");}
}
class DOMSVGSVGElement extends DOMSVGGraphicsElement {}
function __createNamespacedElement(document,namespace,name){
 namespace=namespace==null||namespace===""?null:String(namespace);name=String(name);
 if(!/^(?:[A-Za-z_][\w.-]*:)?[A-Za-z_][\w.-]*$/.test(name))throw new Error("InvalidCharacterError");
 var parts=name.split(":"),prefix=parts.length===2?parts[0]:null,local=parts[parts.length-1];
 if(prefix&&!namespace||prefix==="xml"&&namespace!=="http://www.w3.org/XML/1998/namespace"||(prefix==="xmlns"||name==="xmlns")&&namespace!=="http://www.w3.org/2000/xmlns/"||namespace==="http://www.w3.org/2000/xmlns/"&&prefix!=="xmlns"&&name!=="xmlns")throw new Error("NamespaceError");
 if(namespace==="http://www.w3.org/1999/xhtml")return local==="iframe"?new DOMIFrameElement(document,name):new DOMHTMLElement(name,document);
 if(namespace==="http://www.w3.org/2000/svg"){
  if(local==="svg")return new DOMSVGSVGElement(name,document);
  if(/^(a|circle|ellipse|foreignObject|g|image|line|path|polygon|polyline|rect|switch|text|use)$/.test(local))return new DOMSVGGraphicsElement(name,document);
  return new DOMSVGElement(name,document);
 }
 return new DOMElement(name,document,namespace);
}
`
