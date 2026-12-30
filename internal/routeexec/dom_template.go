package routeexec

// Template contents are an inert tree. Clone, import and adoption share the
// same ownership rules; parsing alone never executes scripts or loads resources.
const domTemplateSrc = `
function __domNamedError(name){var error=new Error(name);error.name=name;return error;}
function __templateOwnerDocument(document){
  if(document.__isTemplateOwnerDocument)return document;
  if(!document.__templateOwnerDocument){
    var inert=new DOMDocument();inert.__isTemplateOwnerDocument=true;
    inert.URL=inert.documentURI=inert.__baseURI="about:blank";
    document.__templateOwnerDocument=inert;
  }
  return document.__templateOwnerDocument;
}
class DOMDocumentFragment extends DOMNode {
  constructor(owner){super(11,"#document-fragment",owner||document);}
  querySelector(selector){return __domQuery(this,selector,true);}
  querySelectorAll(selector){return __domQuery(this,selector,false);}
  getElementById(id){id=String(id);var stack=this.childNodes.slice();while(stack.length){var node=stack.shift();if(node.nodeType===1&&node.id===id)return node;stack.unshift.apply(stack,node.childNodes);}return null;}
}
class DOMTemplateElement extends DOMHTMLElement {
  constructor(owner,name="template"){
    if(!owner||owner.nodeType!==9)throw new TypeError("Illegal constructor");
    super(name,owner);this.__content=new DOMDocumentFragment(__templateOwnerDocument(owner));
    this.__content.__templateHost=this;
  }
  get content(){return this.__content;}
  get innerHTML(){return this.content.childNodes.map(__domSerialize).join("");}
  set innerHTML(value){
    var records=JSON.parse(__parseDocumentFragment(value===null?"":String(value),"template",this.namespaceURI));
    this.content.textContent="";__domMaterialize(records,this.content.ownerDocument,this.content);
  }
}
function __domAdopt(node,owner){
  node.ownerDocument=owner;
  for(const child of node.childNodes)__domAdopt(child,owner);
  if(node instanceof DOMTemplateElement){
    var inert=__templateOwnerDocument(owner);node.content.ownerDocument=inert;
    for(const child of node.content.childNodes)__domAdopt(child,inert);
  }
  if(node.__shadowRoot)__domAdopt(node.__shadowRoot,owner);
}
function __domClone(node,deep,owner){
  if(!(node instanceof DOMNode))throw new TypeError("expected Node");
  if(node.nodeType===9||node instanceof DOMShadowRoot)throw __domNamedError("NotSupportedError");
  var copy=node.nodeType===1?owner.createElementNS(node.namespaceURI,(node.prefix?node.prefix+":":"")+node.localName):node.nodeType===3?owner.createTextNode(node.data):node.nodeType===8?owner.createComment(node.data):node.nodeType===11?owner.createDocumentFragment():node.nodeType===10?new DOMNode(10,node.nodeName,owner):null;
  if(!copy)return __domUnsupported("cloneNode:"+node.nodeType);
  if(node.nodeType===1){
    for(const name of node.getAttributeNames()){
      var attribute=(node.__namespaceAttributes||[]).find(item=>item.name===name);
      if(attribute)copy.setAttributeNS(attribute.namespaceURI,name,attribute.value);
      else copy.setAttribute(name,node.getAttribute(name));
    }
  }
  if(deep){
    for(const child of node.childNodes)copy.appendChild(__domClone(child,true,owner));
    if(node instanceof DOMTemplateElement)for(const child of node.content.childNodes)copy.content.appendChild(__domClone(child,true,copy.content.ownerDocument));
  }
  return copy;
}
DOMDocument.prototype.importNode=function(node,deep){return __domClone(node,!!deep,this);};
DOMDocument.prototype.adoptNode=function(node){
  if(!(node instanceof DOMNode))throw new TypeError("expected Node");
  if(node.nodeType===9||node instanceof DOMShadowRoot)throw __domNamedError("NotSupportedError");
  if(node.parentNode)node.parentNode.removeChild(node);__domAdopt(node,this);return node;
};
function __domConvertNodes(values,owner){
  var nodes=Array.from(values,value=>value instanceof DOMNode?value:owner.createTextNode(String(value)));
  if(nodes.length===1)return nodes[0];
  var fragment=owner.createDocumentFragment();for(const node of nodes)fragment.appendChild(node);return fragment;
}
const __childNodeMethods={
  before:function(){
    var parent=this.parentNode;if(!parent)return;var values=Array.from(arguments),previous=this.previousSibling;
    while(previous&&values.includes(previous))previous=previous.previousSibling;
    var node=__domConvertNodes(values,parent.ownerDocument||parent);
    parent.insertBefore(node,previous?previous.nextSibling:parent.firstChild);
  },
  after:function(){
    var parent=this.parentNode;if(!parent)return;var values=Array.from(arguments),next=this.nextSibling;
    while(next&&values.includes(next))next=next.nextSibling;
    parent.insertBefore(__domConvertNodes(values,parent.ownerDocument||parent),next);
  },
  replaceWith:function(){
    var parent=this.parentNode;if(!parent)return;var values=Array.from(arguments),next=this.nextSibling;
    while(next&&values.includes(next))next=next.nextSibling;
    var node=__domConvertNodes(values,parent.ownerDocument||parent);
    if(this.parentNode===parent)parent.replaceChild(node,this);else parent.insertBefore(node,next);
  }
};
Object.assign(DOMElement.prototype,__childNodeMethods);Object.assign(DOMCharacterData.prototype,__childNodeMethods);
`
