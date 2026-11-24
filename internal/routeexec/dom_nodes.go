package routeexec

// A bounded DOM tree, not a rendering engine. Nodes and relationships originate
// in observed HTML; unsupported APIs are not replaced with callable proxies.
const domNodesSrc = `
var __domNodeCount=0,__domMutations=0;
function __domGap(operation){if(typeof __reportEnvironmentGap==="function")__reportEnvironmentGap(operation,String(new Error().stack).slice(0,2048));}
function __domUnsupported(operation){__domGap(operation);throw new TypeError("unsupported DOM operation: "+operation);}
function __domList(items){Object.defineProperty(items,"item",{value:function(i){return this[i]||null;}});return items;}
function __domMutation(){if(typeof __resizeSchedule==="function")__resizeSchedule();if(++__domMutations>40000)throw new RangeError("DOM mutation limit");if(typeof __intersectionSchedule==="function"&&__intersectionObservers.size)__intersectionSchedule();}
function __domListenerCount(){var count=0,stack=[document];while(stack.length){var node=stack.pop();for(const type of Object.keys(node.__listeners||{}))count+=node.__listeners[type].length;for(const child of node.childNodes)stack.push(child);}return count;}
class DOMNode extends EventTarget {
  constructor(type,name,owner){super();if(++__domNodeCount>20000)throw new RangeError("DOM node limit");this.nodeType=type;this.nodeName=name;this.ownerDocument=owner||null;this.parentNode=null;this.childNodes=__domList([]);}
  prepend(){var reference=this.firstChild;for(const node of arguments)this.insertBefore(node instanceof DOMNode?node:(this.ownerDocument||this).createTextNode(String(node)),reference);}
  get parentElement(){return this.parentNode&&this.parentNode.nodeType===1?this.parentNode:null;}
  get firstChild(){return this.childNodes[0]||null;}
  get lastChild(){return this.childNodes[this.childNodes.length-1]||null;}
  get nextSibling(){if(!this.parentNode)return null;var items=this.parentNode.childNodes;return items[items.indexOf(this)+1]||null;}
  get previousSibling(){if(!this.parentNode)return null;var items=this.parentNode.childNodes;return items[items.indexOf(this)-1]||null;}
  get children(){return __domList(this.childNodes.filter(n=>n.nodeType===1));}
  get firstElementChild(){return this.children[0]||null;}
  get lastElementChild(){var a=this.children;return a[a.length-1]||null;}
  get childElementCount(){return this.children.length;}
  get nextElementSibling(){var n=this.nextSibling;while(n&&n.nodeType!==1)n=n.nextSibling;return n;}
  get previousElementSibling(){var n=this.previousSibling;while(n&&n.nodeType!==1)n=n.previousSibling;return n;}
  get isConnected(){return this.getRootNode({composed:true}).nodeType===9;}
  get baseURI(){return this.nodeType===9?this.__baseURI:(this.ownerDocument?this.ownerDocument.baseURI:"");}
  get nodeValue(){return null;}
  set nodeValue(value){}
  get textContent(){if(this.nodeType===9||this.nodeType===10)return null;return this.childNodes.filter(n=>n.nodeType!==8).map(n=>n.textContent||"").join("");}
  set textContent(value){if(this.nodeType===9||this.nodeType===10)return;__domMutation();var removed=this.childNodes.slice();for(const n of removed)n.parentNode=null;this.childNodes.splice(0);value=value==null?"":String(value);var added=[];if(value){var node=this.ownerDocument.createTextNode(value);node.parentNode=this;this.childNodes.push(node);added.push(node);}if((removed.length||added.length)&&typeof __queueMutation==="function")__queueMutation({type:"childList",target:this,addedNodes:__domList(added),removedNodes:__domList(removed),previousSibling:null,nextSibling:null,attributeName:null,attributeNamespace:null,oldValue:null});}
  hasChildNodes(){return this.childNodes.length>0;}
  getRootNode(options){var n=this;while(n.parentNode)n=n.parentNode;if(options&&options.composed&&n.host)return n.host.getRootNode(options);return n;}
  contains(other){for(var n=other;n;n=n.parentNode)if(n===this)return true;return false;}
  appendChild(node){return this.insertBefore(node,null);}
  insertBefore(node,reference){
    __domMutation();if(!(node instanceof DOMNode)||node.nodeType===9||node.contains(this))throw new Error("HierarchyRequestError");
    if(node instanceof DOMShadowRoot)throw new Error("HierarchyRequestError");for(var ancestor=this;ancestor;ancestor=ancestor.parentNode||ancestor.host)if(ancestor===node)throw new Error("HierarchyRequestError");
    if(reference!==null&&reference.parentNode!==this)throw new Error("NotFoundError");if(node===reference)return node;
    if(node.nodeType===11){for(const child of node.childNodes.slice())this.insertBefore(child,reference);return node;}
    if(node.parentNode)node.parentNode.removeChild(node);
    var owner=this.nodeType===9?this:this.ownerDocument;
    function adopt(n){n.ownerDocument=owner;for(const child of n.childNodes)adopt(child);}adopt(node);
    node.parentNode=this;this.childNodes.splice(reference===null?this.childNodes.length:this.childNodes.indexOf(reference),0,node);if(typeof __queueMutation==="function")__queueMutation({type:"childList",target:this,addedNodes:__domList([node]),removedNodes:__domList([]),previousSibling:node.previousSibling,nextSibling:node.nextSibling,attributeName:null,attributeNamespace:null,oldValue:null});return node;
  }
  removeChild(node){__domMutation();var i=this.childNodes.indexOf(node);if(i<0)throw new Error("NotFoundError");var previous=node.previousSibling,next=node.nextSibling;this.childNodes.splice(i,1);node.parentNode=null;if(typeof __queueMutation==="function")__queueMutation({type:"childList",target:this,addedNodes:__domList([]),removedNodes:__domList([node]),previousSibling:previous,nextSibling:next,attributeName:null,attributeNamespace:null,oldValue:null});return node;}
  replaceChild(node,old){if(node===old)return old;this.insertBefore(node,old);return this.removeChild(old);}
  remove(){if(this.parentNode)this.parentNode.removeChild(this);}
  append(){for(const value of arguments)this.appendChild(value instanceof DOMNode?value:this.ownerDocument.createTextNode(String(value)));}
  cloneNode(deep){
    var copy=this.nodeType===1?this.ownerDocument.createElementNS(this.namespaceURI,(this.prefix?this.prefix+":":"")+this.localName):this.nodeType===3?this.ownerDocument.createTextNode(this.data):this.nodeType===8?this.ownerDocument.createComment(this.data):this.nodeType===11?this.ownerDocument.createDocumentFragment():null;
    if(!copy)return __domUnsupported("cloneNode:"+this.nodeType);
    if(this.nodeType===1)for(const key of Object.keys(this.__attrs))copy.setAttribute(key,this.__attrs[key]);
    if(deep)for(const child of this.childNodes)copy.appendChild(child.cloneNode(true));return copy;
  }
}
class DOMCharacterData extends DOMNode {
  constructor(type,data,owner){super(type,type===3?"#text":"#comment",owner);this.__data=String(data);}
  get data(){return this.__data;}set data(value){__domMutation();var old=this.__data;this.__data=String(value);if(typeof __queueMutation==="function")__queueMutation({type:"characterData",target:this,addedNodes:__domList([]),removedNodes:__domList([]),previousSibling:null,nextSibling:null,attributeName:null,attributeNamespace:null,oldValue:old});}
  get nodeValue(){return this.data;}set nodeValue(value){this.data=value==null?"":String(value);}
  get textContent(){return this.data;}set textContent(value){this.nodeValue=value;}
  get length(){return this.data.length;}
  substringData(offset,count){if(offset<0||offset>this.length)throw new RangeError("IndexSizeError");return this.data.slice(offset,offset+count);}
  appendData(value){this.data+=String(value);}
  deleteData(offset,count){this.replaceData(offset,count,"");}
  insertData(offset,value){this.replaceData(offset,0,value);}
  replaceData(offset,count,value){if(offset<0||offset>this.length)throw new RangeError("IndexSizeError");this.data=this.data.slice(0,offset)+String(value)+this.data.slice(offset+count);}
}
class DOMText extends DOMCharacterData {
  constructor(data,owner){super(3,data,owner);}
  splitText(offset){if(offset<0||offset>this.length)throw new RangeError("IndexSizeError");var next=this.ownerDocument.createTextNode(this.data.slice(offset));this.data=this.data.slice(0,offset);if(this.parentNode)this.parentNode.insertBefore(next,this.nextSibling);return next;}
}
`
