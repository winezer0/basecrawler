package routeexec

// Autonomous elements share the observed DOM tree. Construction never creates
// replacement nodes or supplies data absent from the page and its responses.
const customElementsSrc = `
var __ceDefinitions=new Map(),__ceConstructors=new Map(),__ceStack=[],__ceWaiters=new Map(),__ceMaterializing=0;
function __ceName(name){return /^[a-z][a-z0-9._-]*-[a-z0-9._-]*$/.test(name)&&!['annotation-xml','color-profile','font-face','font-face-src','font-face-uri','font-face-format','font-face-name','missing-glyph'].includes(name);}
function __ceVisit(root,fn){var stack=[root];while(stack.length){var node=stack.pop();fn(node);if(node.__shadowRoot)stack.push(node.__shadowRoot);for(var i=node.childNodes.length-1;i>=0;i--)stack.push(node.childNodes[i]);}}
function __ceCallback(node,name,args){if(node.__ceState!=='custom')return;var callback=node[name];if(typeof callback==='function')try{callback.apply(node,args||[]);}catch(error){__domGap('custom element '+name+': '+String(error));}}
function __ceSetConnection(node,connected){if(node.__ceState!=='custom'||!!node.__ceConnected===connected)return;node.__ceConnected=connected;__ceCallback(node,connected?'connectedCallback':'disconnectedCallback');}
function __ceConnection(root,connected){__ceVisit(root,node=>{if(connected)__ceUpgrade(node);__ceSetConnection(node,connected);});}
function __ceAttribute(node,name,old,value){var definition=__ceConstructors.get(node.constructor);if(definition&&definition.observed.includes(name))__ceCallback(node,'attributeChangedCallback',[name,old,value,null]);}
function __ceUpgrade(node){
 if(!__ceDefinitions||__ceMaterializing||node.nodeType!==1||node.__ceState||node.namespaceURI!=='http://www.w3.org/1999/xhtml'||node.ownerDocument.__isTemplateOwnerDocument)return;
 var definition=__ceDefinitions.get(node.localName);if(!definition)return;
 node.__ceState='constructing';Object.setPrototypeOf(node,definition.ctor.prototype);
 var frame={node:node,ctor:definition.ctor,used:false};__ceStack.push(frame);
 try{
  var result=Reflect.construct(definition.ctor,[]);if(result!==node||!frame.used)throw new TypeError('Invalid custom element construction');
  node.__ceState='custom';
  for(const name of node.getAttributeNames())__ceAttribute(node,name,null,node.getAttribute(name));
  if(node.isConnected)__ceSetConnection(node,true);
 }catch(error){node.__ceState='failed';__domGap('custom element constructor: '+String(error));}
 finally{__ceStack.pop();}
}
class DOMCustomElementRegistry {
 define(name,ctor,options){
  name=String(name);if(!__ceName(name))throw __domNamedError('SyntaxError');
  if(__ceDefinitions.has(name)||__ceConstructors.has(ctor))throw __domNamedError('NotSupportedError');
  if(options&&options.extends!==undefined)return __domUnsupported('customized built-in elements');
  if(typeof ctor!=='function'||!(ctor.prototype instanceof DOMHTMLElement))throw new TypeError('Expected HTMLElement subclass');
  if(__ceDefinitions.size>=512)throw new RangeError('Custom element definition limit');
  var observed=Array.from(ctor.observedAttributes||[],String);
  var definition={name:name,ctor:ctor,observed:observed};__ceDefinitions.set(name,definition);__ceConstructors.set(ctor,definition);
  __ceVisit(document,__ceUpgrade);
  for(const resolve of __ceWaiters.get(name)||[])resolve(ctor);__ceWaiters.delete(name);
 }
 get(name){var definition=__ceDefinitions.get(String(name));return definition?definition.ctor:undefined;}
 whenDefined(name){name=String(name);if(!__ceName(name))return Promise.reject(__domNamedError('SyntaxError'));var definition=__ceDefinitions.get(name);if(definition)return Promise.resolve(definition.ctor);if(__ceWaiters.size>=512&&!__ceWaiters.has(name))return Promise.reject(new RangeError('Custom element waiter limit'));return new Promise(resolve=>{var list=__ceWaiters.get(name)||[];if(list.length>=512)throw new RangeError('Custom element waiter limit');list.push(resolve);__ceWaiters.set(name,list);});}
 upgrade(root){if(!(root instanceof DOMNode))throw new TypeError('Expected Node');__ceVisit(root,__ceUpgrade);}
}
globalThis.CustomElementRegistry=window.CustomElementRegistry=DOMCustomElementRegistry;
globalThis.customElements=window.customElements=new DOMCustomElementRegistry();
`
