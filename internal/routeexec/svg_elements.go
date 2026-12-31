package routeexec

// Namespace-specific interfaces preserve actual element identity. Graphics
// measurements remain unknown until backed by a real SVG geometry solver.
const svgElementsSrc = `
class DOMHTMLElement extends DOMElement {constructor(name,owner){
 if(name===undefined){
  var frame=typeof __ceStack==='undefined'?null:__ceStack[__ceStack.length-1];
  if(frame&&frame.ctor===new.target){if(frame.used)throw new TypeError("Already constructed");frame.used=true;return frame.node;}
  var definition=typeof __ceConstructors==='undefined'?null:__ceConstructors.get(new.target);
  if(!definition)throw new TypeError("Illegal constructor");
  name=definition.name;owner=document;
 }
 super(name,owner,"http://www.w3.org/1999/xhtml");
 if(typeof __ceConstructors!=='undefined'&&__ceConstructors.has(new.target))this.__ceState='custom';
}}
class DOMSVGAnimatedString {
 constructor(element,attribute,fallbackNamespace){this.__element=element;this.__attribute=attribute;this.__fallbackNamespace=fallbackNamespace;}
 get baseVal(){var value=this.__element.getAttribute(this.__attribute);return value===null&&this.__fallbackNamespace?this.__element.getAttributeNS(this.__fallbackNamespace,this.__attribute)||"":value||"";}
 set baseVal(value){this.__element.setAttribute(this.__attribute,value);}
 get animVal(){return this.baseVal;}
}
class DOMSVGElement extends DOMElement {
 constructor(name,owner){super(name,owner,"http://www.w3.org/2000/svg");this.__svgClassName=new DOMSVGAnimatedString(this,"class");}
 get className(){return this.__svgClassName;}
 get ownerSVGElement(){for(var node=this.parentElement;node;node=node.parentElement)if(node instanceof DOMSVGSVGElement)return node;return null;}
}
class DOMSVGGraphicsElement extends DOMSVGElement {
 __unknownGeometry(method){return __geometryUnknown("SVG geometry "+method,{target:__geometryOrigin(this)});}
 getBBox(){return this.__unknownGeometry("getBBox");}
 getCTM(){return this.__unknownGeometry("getCTM");}
 getScreenCTM(){return this.__unknownGeometry("getScreenCTM");}
}
class DOMSVGSVGElement extends DOMSVGGraphicsElement {}
class DOMSVGAElement extends DOMSVGGraphicsElement {
 constructor(name,owner){super(name,owner);this.__svgHref=new DOMSVGAnimatedString(this,"href","http://www.w3.org/1999/xlink");this.__svgTarget=new DOMSVGAnimatedString(this,"target");}
 get href(){return this.__svgHref;}
 get target(){return this.__svgTarget;}
}
function __createNamespacedElement(document,namespace,name){
 namespace=namespace==null||namespace===""?null:String(namespace);name=String(name);
 if(!/^(?:[A-Za-z_][\w.-]*:)?[A-Za-z_][\w.-]*$/.test(name))throw new Error("InvalidCharacterError");
 var parts=name.split(":"),prefix=parts.length===2?parts[0]:null,local=parts[parts.length-1];
 if(prefix&&!namespace||prefix==="xml"&&namespace!=="http://www.w3.org/XML/1998/namespace"||(prefix==="xmlns"||name==="xmlns")&&namespace!=="http://www.w3.org/2000/xmlns/"||namespace==="http://www.w3.org/2000/xmlns/"&&prefix!=="xmlns"&&name!=="xmlns")throw new Error("NamespaceError");
 if(namespace==="http://www.w3.org/1999/xhtml"){var element=local==="iframe"?new DOMIFrameElement(document,name):local==="template"?new DOMTemplateElement(document,name):local==="select"?new DOMSelectElement(document,name):local==="option"?new DOMOptionElement(document,name):new DOMHTMLElement(name,document);if(typeof __ceUpgrade==='function')__ceUpgrade(element);return element;}
 if(namespace==="http://www.w3.org/2000/svg"){
  if(local==="svg")return new DOMSVGSVGElement(name,document);
  if(local==="a")return new DOMSVGAElement(name,document);
  if(/^(a|circle|ellipse|foreignObject|g|image|line|path|polygon|polyline|rect|switch|text|use)$/.test(local))return new DOMSVGGraphicsElement(name,document);
  return new DOMSVGElement(name,document);
 }
 return new DOMElement(name,document,namespace);
}
`
