package routeexec

// Automatic distribution is computed from observed light and shadow trees.
// It changes the rendered ancestry, never DOM ownership or selector scope.
const domSlotsSrc = `
var __allSlots=new Set(),__slotSignals=new Set(),__slotTaskPending=false;
function __slotFor(node){
 var host=node.parentNode;if(!host||!host.__shadowRoot||node.nodeType!==1&&node.nodeType!==3)return null;
 var name=node.nodeType===1?node.getAttribute('slot')||'':'';
 for(const slot of host.__shadowRoot.querySelectorAll('slot'))if(slot.name===name)return slot;
 return null;
}
function __slotAssigned(slot){
 var root=slot.getRootNode();if(!(root instanceof DOMShadowRoot))return [];
 return root.host.childNodes.filter(node=>__slotFor(node)===slot);
}
function __slotFlatten(slot,seen){
 if(seen.has(slot))throw new RangeError('Slot flattening cycle');seen.add(slot);
 if(!(slot.getRootNode() instanceof DOMShadowRoot)){seen.delete(slot);return [];}
 var assigned=__slotAssigned(slot),nodes=assigned.length?assigned:slot.childNodes.filter(node=>node.nodeType===1||node.nodeType===3),out=[];
 for(const node of nodes){if(node instanceof DOMSlotElement&&node.getRootNode() instanceof DOMShadowRoot)out.push(...__slotFlatten(node,seen));else out.push(node);}
 seen.delete(slot);return out;
}
function __slotSame(a,b){return a.length===b.length&&a.every((node,index)=>node===b[index]);}
function __slotObserve(){
 for(const slot of __allSlots){
  var shadow=slot.getRootNode() instanceof DOMShadowRoot,next=__slotAssigned(slot),fallback=slot.childNodes.filter(node=>node.nodeType===1||node.nodeType===3);
  if(!__slotSame(next,slot.__slotPrevious)||shadow&&slot.__slotWasShadow&&!next.length&&!slot.__slotPrevious.length&&!__slotSame(fallback,slot.__slotFallback))__slotSignals.add(slot);
  slot.__slotPrevious=next;slot.__slotFallback=fallback;slot.__slotWasShadow=shadow;
 }
}
function __slotSchedule(){
 if(typeof __allSlots==='undefined'||!__allSlots.size)return;
 // Mutation hooks run before the next write. Retain intermediate changes as
 // well as the state after the final write, then coalesce signals per slot.
 __slotObserve();if(__slotTaskPending)return;
 __slotTaskPending=true;queueMicrotask(()=>{
  __slotTaskPending=false;__slotObserve();var changed=Array.from(__slotSignals);__slotSignals.clear();
  for(const slot of changed)slot.dispatchEvent(new Event('slotchange',{bubbles:true}));
 });
}
function __flatParent(node){
 var parent=node.parentNode;
 if(parent instanceof DOMShadowRoot)return parent.host;
 if(parent&&parent.__shadowRoot)return __slotFor(node);
 if(parent instanceof DOMSlotElement&&parent.getRootNode() instanceof DOMShadowRoot&&__slotAssigned(parent).length)return null;
 return parent;
}
function __flatIncluded(node){for(var current=node;current;current=__flatParent(current))if(current.nodeType===9)return true;return false;}
Object.defineProperty(DOMNode.prototype,'assignedSlot',{get:function(){var slot=__slotFor(this);return slot&&slot.getRootNode().mode==='open'?slot:null;}});
Object.defineProperty(DOMElement.prototype,'slot',{get:function(){return this.getAttribute('slot')||'';},set:function(value){this.setAttribute('slot',value);}});
class DOMSlotElement extends DOMHTMLElement {
 constructor(owner,name='slot'){super(name,owner);this.__slotPrevious=[];this.__slotFallback=[];this.__slotWasShadow=false;__allSlots.add(this);__slotSchedule();}
 assignedNodes(options){return options&&options.flatten?__slotFlatten(this,new Set()):__slotAssigned(this);}
 assignedElements(options){return this.assignedNodes(options).filter(node=>node.nodeType===1);}
 assign(){return __domUnsupported('manual slot assignment');}
}
globalThis.HTMLSlotElement=window.HTMLSlotElement=DOMSlotElement;
`
