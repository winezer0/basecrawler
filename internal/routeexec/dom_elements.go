package routeexec

const domElementsSrc = `
class DOMElement extends DOMNode {
  constructor(name,owner,namespace){
    namespace=namespace===undefined?"http://www.w3.org/1999/xhtml":namespace;name=String(name);
    super(1,namespace==="http://www.w3.org/1999/xhtml"?name.toUpperCase():name,owner);
    var parts=name.split(":");this.prefix=parts.length===2?parts[0]:null;this.localName=parts[parts.length-1];if(namespace==="http://www.w3.org/1999/xhtml")this.localName=this.localName.toLowerCase();this.tagName=this.nodeName;this.namespaceURI=namespace;this.__attrs=Object.create(null);
    this.__style=__createInlineStyle(this);
    var element=this;
    this.classList={contains:function(token){return (element.getAttribute("class")||"").split(/\s+/).includes(String(token));},add:function(){var tokens=(element.getAttribute("class")||"").split(/\s+/).filter(Boolean);for(const token of arguments){if(!token||/\s/.test(token))throw new Error("InvalidCharacterError");if(!tokens.includes(String(token)))tokens.push(String(token));}element.setAttribute("class",tokens.join(" "));},remove:function(){var remove=Array.from(arguments).map(String);element.setAttribute("class",(element.getAttribute("class")||"").split(/\s+/).filter(token=>!remove.includes(token)).join(" "));},toggle:function(token,force){var exists=this.contains(token),add=force===undefined?!exists:!!force;if(add)this.add(token);else this.remove(token);return add;}};
  }
  __attributeName(name){name=String(name);return this.namespaceURI==="http://www.w3.org/1999/xhtml"?name.toLowerCase():name;}
  get style(){return this.__style;}set style(value){this.__style.cssText=value;}
  get shadowRoot(){return this.__shadowRoot&&this.__shadowRoot.mode==="open"?this.__shadowRoot:null;}
  attachShadow(options){if(options&&options.slotAssignment&&options.slotAssignment!=="named")return __domUnsupported("manual slot assignment");if(!options||!['open','closed'].includes(options.mode))throw new TypeError("invalid shadow mode");if(this.__shadowRoot)throw new Error("NotSupportedError");if(this.namespaceURI!=="http://www.w3.org/1999/xhtml"||!this.localName.includes("-")&&!/^(article|aside|blockquote|body|div|footer|h[1-6]|header|main|nav|p|section|span)$/.test(this.localName))throw new Error("NotSupportedError");__domMutation();this.__shadowRoot=new DOMShadowRoot(this,options.mode);return this.__shadowRoot;}
  getAttribute(name){name=this.__attributeName(name);return Object.prototype.hasOwnProperty.call(this.__attrs,name)?this.__attrs[name]:null;}
  hasAttribute(name){return this.getAttribute(name)!==null;}
  toggleAttribute(name,force){name=this.__attributeName(name);if(!/^[A-Za-z_:][\w.:-]*$/.test(name))throw new Error("InvalidCharacterError");var present=this.hasAttribute(name),desired=arguments.length<2?!present:!!force;if(desired&&!present)this.setAttribute(name,"");if(!desired&&present)this.removeAttribute(name);return desired;}
  setAttribute(name,value){__domMutation();name=this.__attributeName(name);var old=this.getAttribute(name);this.__attrs[name]=String(value);if(typeof __selectAttributeChanged==="function")__selectAttributeChanged(this,name);if(typeof __queueMutation==="function")__queueMutation({type:"attributes",target:this,attributeName:name,attributeNamespace:null,oldValue:old,addedNodes:__domList([]),removedNodes:__domList([]),previousSibling:null,nextSibling:null});if(typeof __ceAttribute==="function")__ceAttribute(this,name,old,this.getAttribute(name));}
  removeAttribute(name){__domMutation();name=this.__attributeName(name);var old=this.getAttribute(name);if(this.__attributeNodes&&this.__attributeNodes[name]){this.__attributeNodes[name].__value=this.__attrs[name];this.__attributeNodes[name].ownerElement=null;delete this.__attributeNodes[name];}delete this.__attrs[name];if(typeof __selectAttributeChanged==="function")__selectAttributeChanged(this,name);if(old!==null&&typeof __queueMutation==="function")__queueMutation({type:"attributes",target:this,attributeName:name,attributeNamespace:null,oldValue:old,addedNodes:__domList([]),removedNodes:__domList([]),previousSibling:null,nextSibling:null});if(typeof __ceAttribute==="function")__ceAttribute(this,name,old,this.getAttribute(name));}
  getAttributeNames(){return Object.keys(this.__attrs);}
  getAttributeNode(name){
    name=this.__attributeName(name);if(!this.hasAttribute(name))return null;
    if(!this.__attributeNodes)this.__attributeNodes=Object.create(null);
    if(!this.__attributeNodes[name]){this.__attributeNodes[name]={nodeType:2,name:name,nodeName:name,localName:name,ownerElement:this,namespaceURI:null,__value:this.getAttribute(name),get value(){return this.ownerElement?this.ownerElement.getAttribute(name)||"":this.__value;},set value(value){this.__value=String(value);if(this.ownerElement)this.ownerElement.setAttribute(name,value);},get nodeValue(){return this.value;},set nodeValue(value){this.value=value;}};}
    return this.__attributeNodes[name];
  }
  removeAttributeNode(attribute){if(!attribute||attribute.ownerElement!==this||this.getAttributeNode(attribute.name)!==attribute)throw new Error("NotFoundError");this.removeAttribute(attribute.name);return attribute;}
  get attributes(){
    if(!this.__namedAttributes){var element=this;this.__namedAttributes=new Proxy({},{get:function(target,key){
      if(key==="length")return Object.keys(element.__attrs).length;
      if(key==="item")return index=>{var name=Object.keys(element.__attrs)[index];return name===undefined?null:element.getAttributeNode(name);};
      if(key==="getNamedItem")return name=>element.getAttributeNode(name);
      if(key===Symbol.iterator)return function*(){for(const name of Object.keys(element.__attrs))yield element.getAttributeNode(name);};
      if(typeof key==="string"&&/^\d+$/.test(key)){var name=Object.keys(element.__attrs)[Number(key)];return name===undefined?undefined:element.getAttributeNode(name);}
      return undefined;
    }});}return this.__namedAttributes;
  }
  get id(){return this.getAttribute("id")||"";}set id(value){this.setAttribute("id",value);}
  get className(){return this.getAttribute("class")||"";}set className(value){this.setAttribute("class",value);}
  get text(){return this.textContent;}set text(value){this.textContent=value;}
  get value(){return this.__value===undefined?this.getAttribute("value")||"":this.__value;}set value(value){this.__value=String(value);}
  get checked(){return this.__checked===undefined?this.hasAttribute("checked"):this.__checked;}set checked(value){this.__checked=!!value;}
  get defaultValue(){return this.getAttribute("value")||"";}set defaultValue(value){this.setAttribute("value",value);}
  get defaultChecked(){return this.hasAttribute("checked");}set defaultChecked(value){if(value)this.setAttribute("checked","");else this.removeAttribute("checked");}
  get disabled(){return this.hasAttribute("disabled");}set disabled(value){if(value)this.setAttribute("disabled","");else this.removeAttribute("disabled");}
  get hidden(){return this.hasAttribute("hidden");}set hidden(value){if(value)this.setAttribute("hidden","");else this.removeAttribute("hidden");}
  get inert(){return this.hasAttribute("inert");}set inert(value){if(value)this.setAttribute("inert","");else this.removeAttribute("inert");}
  get href(){var raw=this.getAttribute("href");if(raw===null)return "";try{return new URL(raw,this.baseURI).href;}catch(e){return raw;}}set href(value){this.setAttribute("href",value);}
  get src(){var raw=this.getAttribute("src");if(raw===null)return "";try{return new URL(raw,this.baseURI).href;}catch(e){return raw;}}set src(value){this.setAttribute("src",value);}
  get rel(){return this.getAttribute("rel")||"";}set rel(value){this.setAttribute("rel",value);}
  get name(){return this.getAttribute("name")||"";}set name(value){this.setAttribute("name",value);}
  get type(){return this.getAttribute("type")||"";}set type(value){this.setAttribute("type",value);}
  get dataset(){var out=Object.create(null);for(const name of this.getAttributeNames())if(name.startsWith("data-"))out[name.slice(5).replace(/-([a-z])/g,(_,c)=>c.toUpperCase())]=this.getAttribute(name);return out;}
  matches(selector){return __domCompileSelector(selector)(this,this);}
  closest(selector){var match=__domCompileSelector(selector);for(var n=this;n;n=n.parentElement)if(match(n,this))return n;return null;}
  querySelector(selector){return __domQuery(this,selector,true);}
  querySelectorAll(selector){return __domQuery(this,selector,false);}
  getElementsByTagName(tag){return __domQuery(this,String(tag),false);}
  getElementsByClassName(names){return __domQuery(this,String(names).trim().split(/\s+/).map(name=>"."+name).join(""),false);}
  get innerHTML(){return this.childNodes.map(__domSerialize).join("");}
  set innerHTML(value){var records=JSON.parse(__parseDocumentFragment(value===null?"":String(value),this.localName,this.namespaceURI)),fragment=this.ownerDocument.createDocumentFragment();__domMaterialize(records,this.ownerDocument,fragment);this.textContent="";this.appendChild(fragment);}
  get outerHTML(){return __domSerialize(this);}
}
` + svgElementsSrc + `
class DOMIFrameElement extends DOMHTMLElement {constructor(owner,name="iframe"){super(name,owner);}}
class DOMShadowRoot extends DOMNode {
 constructor(host,mode){super(11,"#document-fragment",host.ownerDocument);this.host=host;this.mode=mode;}
 querySelector(selector){return __domQuery(this,selector,true);}
 querySelectorAll(selector){return __domQuery(this,selector,false);}
 get innerHTML(){return this.childNodes.map(__domSerialize).join("");}
 set innerHTML(value){var records=JSON.parse(__parseDocumentFragment(value===null?"":String(value),this.host.localName,this.host.namespaceURI)),fragment=this.ownerDocument.createDocumentFragment();__domMaterialize(records,this.ownerDocument,fragment);this.textContent="";this.appendChild(fragment);}
}
` + domSlotsSrc + `
class DOMDocument extends DOMNode {
  constructor(){super(9,"#document",null);this.__baseURI="";this.URL="";this.documentURI="";this.readyState="complete";this.contentType="text/html";this.compatMode="CSS1Compat";this.characterSet="UTF-8";}
  get documentElement(){return this.children.find(n=>n.localName==="html")||null;}
  get head(){var root=this.documentElement;return root?root.children.find(n=>n.localName==="head")||null:null;}
  get body(){var root=this.documentElement;return root?root.children.find(n=>n.localName==="body")||null:null;}
  get doctype(){return this.childNodes.find(n=>n.nodeType===10)||null;}
  get defaultView(){return this.__isTemplateOwnerDocument?null:window;}
  get location(){return this.__isTemplateOwnerDocument?null:location;}
  get activeElement(){return this.body;}
  get title(){var node=this.querySelector("title");return node?node.textContent:"";}
  get scripts(){return this.getElementsByTagName("script");}
  get links(){return this.querySelectorAll("a[href],area[href]");}
  get currentScript(){return this.__isTemplateOwnerDocument?null:__classicScriptContext.CurrentScript();}
  createElement(name){name=String(name);if(!/^[A-Za-z][\w.-]*$/.test(name))throw new Error("InvalidCharacterError");return this.createElementNS("http://www.w3.org/1999/xhtml",name.toLowerCase());}
  createElementNS(namespace,name){return namespace==="http://www.w3.org/1999/xhtml"&&name==="slot"?new DOMSlotElement(this):__createNamespacedElement(this,namespace,name);}
  createTextNode(data){return new DOMText(String(data),this);}
  createComment(data){return new DOMCharacterData(8,String(data),this);}
  createDocumentFragment(){return new DOMDocumentFragment(this);}
  getElementById(id){id=String(id);var stack=this.childNodes.slice();while(stack.length){var n=stack.shift();if(n.nodeType===1&&n.id===id)return n;stack.unshift.apply(stack,n.childNodes);}return null;}
  getElementsByName(name){name=String(name);var out=[],stack=this.childNodes.slice();while(stack.length){var n=stack.shift();if(n.nodeType===1&&n.getAttribute("name")===name)out.push(n);stack.unshift.apply(stack,n.childNodes);}return __domList(out);}
  querySelector(selector){return __domQuery(this,selector,true);}
  querySelectorAll(selector){return __domQuery(this,selector,false);}
  getElementsByTagName(tag){return __domQuery(this,String(tag),false);}
  getElementsByClassName(names){return __domQuery(this,String(names).trim().split(/\s+/).map(name=>"."+name).join(""),false);}
  createEvent(kind){var event=new Event("");event.initEvent=function(type,bubbles,cancelable){this.type=String(type);this.bubbles=!!bubbles;this.cancelable=!!cancelable;};return event;}
}
function __domSerialize(node){
  function escape(text,attr){return String(text).replace(/&/g,"&amp;").replace(/</g,"&lt;").replace(/>/g,"&gt;").replace(/"/g,attr?"&quot;":'"');}
  if(node.nodeType===3)return node.parentElement&&/^(script|style)$/.test(node.parentElement.localName)?node.data:escape(node.data,false);
  if(node.nodeType===8)return "<!--"+node.data+"-->";if(node.nodeType===10)return "<!DOCTYPE "+node.nodeName+">";
  if(node.nodeType!==1)return node.childNodes.map(__domSerialize).join("");
  var qualified=(node.prefix?node.prefix+":":"")+node.localName,out="<"+qualified;for(const name of node.getAttributeNames())out+=" "+name+'="'+escape(node.getAttribute(name),true)+'"';out+=">";
  if(!/^(area|base|br|col|embed|hr|img|input|link|meta|param|source|track|wbr)$/.test(node.localName))out+=(node instanceof DOMTemplateElement?node.content:node).childNodes.map(__domSerialize).join("")+"</"+qualified+">";return out;
}
`

const domSnapshotSrc = `
function __domMaterialize(records,document,root){
  var nodes=[];
  if(typeof __ceMaterializing==='number')__ceMaterializing++;
  try{
  for(const record of records){
    var node,parent=record.parent>=0?nodes[record.parent]:null;
    if(parent instanceof DOMTemplateElement)parent=parent.content;
    var owner=parent?(parent.nodeType===9?parent:parent.ownerDocument):document;
    if(record.type===9)node=root;
    else if(record.type===1){var ns=record.namespace==="svg"?"http://www.w3.org/2000/svg":record.namespace==="math"?"http://www.w3.org/1998/Math/MathML":"http://www.w3.org/1999/xhtml";node=owner.createElementNS(ns,record.name);for(const key of Object.keys(record.attrs||{}))node.__attrs[key]=record.attrs[key];}
    else if(record.type===3)node=owner.createTextNode(record.data||"");
    else if(record.type===8)node=owner.createComment(record.data||"");
    else node=new DOMNode(record.type,record.name,owner);
    nodes.push(node);if(parent){node.parentNode=parent;parent.childNodes.push(node);}
  }
  }finally{if(typeof __ceMaterializing==='number')__ceMaterializing--;}
  if(typeof __ceVisit==='function'&&!__ceMaterializing)__ceVisit(root,__ceUpgrade);
  return root;
}
var __snapshotRecords=JSON.parse(__documentSnapshotJSON);
var __observedDOMDocument=new DOMDocument();
__observedDOMDocument.URL=__observedDocumentURL||location.href;__observedDOMDocument.documentURI=__observedDOMDocument.URL;
__domMaterialize(__snapshotRecords,__observedDOMDocument,__observedDOMDocument);
__observedDOMDocument.__baseURI=__observedDocumentBase||__observedDOMDocument.URL;
if(!__observedDocumentBase){var __baseElement=__observedDOMDocument.querySelector("base[href]");if(__baseElement)try{__observedDOMDocument.__baseURI=new URL(__baseElement.getAttribute("href"),__observedDOMDocument.URL).href;}catch(error){}}
globalThis.document=window.document=self.document=__observedDOMDocument;
globalThis.Node=window.Node=DOMNode;globalThis.Element=window.Element=DOMElement;globalThis.HTMLElement=window.HTMLElement=DOMHTMLElement;
globalThis.SVGElement=window.SVGElement=DOMSVGElement;globalThis.SVGGraphicsElement=window.SVGGraphicsElement=DOMSVGGraphicsElement;globalThis.SVGSVGElement=window.SVGSVGElement=DOMSVGSVGElement;globalThis.SVGAnimatedString=window.SVGAnimatedString=DOMSVGAnimatedString;
globalThis.SVGAElement=window.SVGAElement=DOMSVGAElement;
globalThis.Document=window.Document=DOMDocument;globalThis.Text=window.Text=DOMText;
globalThis.HTMLIFrameElement=window.HTMLIFrameElement=DOMIFrameElement;
globalThis.HTMLTemplateElement=window.HTMLTemplateElement=DOMTemplateElement;
globalThis.HTMLSelectElement=window.HTMLSelectElement=DOMSelectElement;
globalThis.HTMLOptionElement=window.HTMLOptionElement=DOMOptionElement;
for(var __initialSelect of document.querySelectorAll("select"))__initialSelect.__resetSelection();
globalThis.DocumentFragment=window.DocumentFragment=DOMDocumentFragment;
globalThis.ShadowRoot=window.ShadowRoot=DOMShadowRoot;
Object.assign(DOMNode,{ELEMENT_NODE:1,TEXT_NODE:3,COMMENT_NODE:8,DOCUMENT_NODE:9,DOCUMENT_TYPE_NODE:10,DOCUMENT_FRAGMENT_NODE:11});
__snapshotRecords=null;__documentSnapshotJSON=null;
` + customElementsSrc
