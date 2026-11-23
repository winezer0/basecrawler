package routeexec

const domElementsSrc = `
class DOMElement extends DOMNode {
  constructor(name,owner,namespace){
    namespace=namespace||"http://www.w3.org/1999/xhtml";name=String(name);
    super(1,namespace==="http://www.w3.org/1999/xhtml"?name.toUpperCase():name,owner);
    this.localName=namespace==="http://www.w3.org/1999/xhtml"?name.toLowerCase():name;this.tagName=this.nodeName;this.namespaceURI=namespace;this.__attrs=Object.create(null);
    this.style={setProperty:function(name,value){this[name]=String(value);},getPropertyValue:function(name){return typeof this[name]==="string"?this[name]:"";},removeProperty:function(name){var old=this.getPropertyValue(name);delete this[name];return old;}};
    var element=this;
    this.classList={contains:function(token){return element.className.split(/\s+/).includes(String(token));},add:function(){var tokens=element.className.split(/\s+/).filter(Boolean);for(const token of arguments){if(!token||/\s/.test(token))throw new Error("InvalidCharacterError");if(!tokens.includes(String(token)))tokens.push(String(token));}element.className=tokens.join(" ");},remove:function(){var remove=Array.from(arguments).map(String);element.className=element.className.split(/\s+/).filter(token=>!remove.includes(token)).join(" ");},toggle:function(token,force){var exists=this.contains(token),add=force===undefined?!exists:!!force;if(add)this.add(token);else this.remove(token);return add;}};
  }
  __attributeName(name){name=String(name);return this.namespaceURI==="http://www.w3.org/1999/xhtml"?name.toLowerCase():name;}
  getAttribute(name){name=this.__attributeName(name);return Object.prototype.hasOwnProperty.call(this.__attrs,name)?this.__attrs[name]:null;}
  hasAttribute(name){return this.getAttribute(name)!==null;}
  setAttribute(name,value){__domMutation();this.__attrs[this.__attributeName(name)]=String(value);}
  removeAttribute(name){__domMutation();delete this.__attrs[this.__attributeName(name)];}
  getAttributeNames(){return Object.keys(this.__attrs);}
  get attributes(){return __domList(Object.keys(this.__attrs).map(name=>({name:name,value:this.__attrs[name],nodeName:name,nodeValue:this.__attrs[name],namespaceURI:null})));}
  get id(){return this.getAttribute("id")||"";}set id(value){this.setAttribute("id",value);}
  get className(){return this.getAttribute("class")||"";}set className(value){this.setAttribute("class",value);}
  get text(){return this.textContent;}set text(value){this.textContent=value;}
  get value(){return this.__value===undefined?this.getAttribute("value")||"":this.__value;}set value(value){this.__value=String(value);}
  get checked(){return this.__checked===undefined?this.hasAttribute("checked"):this.__checked;}set checked(value){this.__checked=!!value;}
  get defaultValue(){return this.getAttribute("value")||"";}set defaultValue(value){this.setAttribute("value",value);}
  get defaultChecked(){return this.hasAttribute("checked");}set defaultChecked(value){if(value)this.setAttribute("checked","");else this.removeAttribute("checked");}
  get disabled(){return this.hasAttribute("disabled");}set disabled(value){if(value)this.setAttribute("disabled","");else this.removeAttribute("disabled");}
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
  set innerHTML(value){__domUnsupported("Element.innerHTML setter");}
  get outerHTML(){return __domSerialize(this);}
}
class DOMDocument extends DOMNode {
  constructor(){super(9,"#document",null);this.__baseURI="";this.URL="";this.documentURI="";this.readyState="complete";this.contentType="text/html";this.compatMode="CSS1Compat";this.characterSet="UTF-8";}
  get documentElement(){return this.children.find(n=>n.localName==="html")||null;}
  get head(){var root=this.documentElement;return root?root.children.find(n=>n.localName==="head")||null:null;}
  get body(){var root=this.documentElement;return root?root.children.find(n=>n.localName==="body")||null:null;}
  get doctype(){return this.childNodes.find(n=>n.nodeType===10)||null;}
  get defaultView(){return window;}
  get location(){return location;}
  get activeElement(){return this.body;}
  get title(){var node=this.querySelector("title");return node?node.textContent:"";}
  get scripts(){return this.getElementsByTagName("script");}
  get links(){return this.querySelectorAll("a[href],area[href]");}
  get currentScript(){return null;}
  createElement(name){name=String(name);if(!/^[A-Za-z][\w.-]*$/.test(name))throw new Error("InvalidCharacterError");return new DOMElement(name,this);}
  createElementNS(namespace,name){return new DOMElement(name,this,namespace);}
  createTextNode(data){return new DOMText(String(data),this);}
  createComment(data){return new DOMCharacterData(8,String(data),this);}
  createDocumentFragment(){return new DOMNode(11,"#document-fragment",this);}
  getElementById(id){id=String(id);var stack=this.childNodes.slice();while(stack.length){var n=stack.shift();if(n.nodeType===1&&n.id===id)return n;stack.unshift.apply(stack,n.childNodes);}return null;}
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
  var out="<"+node.localName;for(const name of node.getAttributeNames())out+=" "+name+'="'+escape(node.getAttribute(name),true)+'"';out+=">";
  if(!/^(area|base|br|col|embed|hr|img|input|link|meta|param|source|track|wbr)$/.test(node.localName))out+=node.childNodes.map(__domSerialize).join("")+"</"+node.localName+">";return out;
}
`

const domSnapshotSrc = `
var __snapshotRecords=JSON.parse(__documentSnapshotJSON),__snapshotNodes=[];
var __observedDOMDocument=new DOMDocument();
__observedDOMDocument.URL=__observedDocumentURL||location.href;__observedDOMDocument.documentURI=__observedDOMDocument.URL;
for(var __i=0;__i<__snapshotRecords.length;__i++){
  var __record=__snapshotRecords[__i],__node;
  if(__record.type===9)__node=__observedDOMDocument;
  else if(__record.type===1){var __ns=__record.namespace==="svg"?"http://www.w3.org/2000/svg":__record.namespace==="math"?"http://www.w3.org/1998/Math/MathML":"http://www.w3.org/1999/xhtml";__node=__observedDOMDocument.createElementNS(__ns,__record.name);for(const key of Object.keys(__record.attrs||{}))__node.__attrs[key]=__record.attrs[key];}
  else if(__record.type===3)__node=__observedDOMDocument.createTextNode(__record.data||"");
  else if(__record.type===8)__node=__observedDOMDocument.createComment(__record.data||"");
  else __node=new DOMNode(__record.type,__record.name,__observedDOMDocument);
  __snapshotNodes.push(__node);if(__record.parent>=0){__node.parentNode=__snapshotNodes[__record.parent];__node.parentNode.childNodes.push(__node);}
}
__observedDOMDocument.__baseURI=__observedDocumentBase||__observedDOMDocument.URL;
if(!__observedDocumentBase){var __baseElement=__observedDOMDocument.querySelector("base[href]");if(__baseElement)try{__observedDOMDocument.__baseURI=new URL(__baseElement.getAttribute("href"),__observedDOMDocument.URL).href;}catch(error){}}
globalThis.document=window.document=self.document=__observedDOMDocument;
globalThis.Node=window.Node=DOMNode;globalThis.Element=window.Element=DOMElement;globalThis.HTMLElement=window.HTMLElement=DOMElement;
globalThis.Document=window.Document=DOMDocument;globalThis.Text=window.Text=DOMText;
Object.assign(DOMNode,{ELEMENT_NODE:1,TEXT_NODE:3,COMMENT_NODE:8,DOCUMENT_NODE:9,DOCUMENT_TYPE_NODE:10,DOCUMENT_FRAGMENT_NODE:11});
__snapshotRecords=null;__snapshotNodes=null;__documentSnapshotJSON=null;
`
