package routeexec

// Only observed DOM nodes are replayed, once per VM. Every callback runs inside
// the existing interrupt/deadline and task pump. No network occurs in the VM.
const interactionSrc = `
var __interactionSeen=new WeakSet(),__interactionQueue=[],__interactionIndex=0,__interactionRevision=-1;
function __interactionEligible(node){
 if(!node.isConnected || node.hasAttribute("disabled") || node.getAttribute("aria-disabled")==="true")return false;
 var control=/^(button|input|select|textarea)$/.test(node.localName);
 for(var ancestor=node;ancestor;ancestor=ancestor.parentElement){
  if(ancestor.hasAttribute("inert"))return false;
  if(control && ancestor.localName==="fieldset" && ancestor.hasAttribute("disabled")){
   var legend=ancestor.children.find(child=>child.localName==="legend");
   if(!legend || !legend.contains(node))return false;
  }
  if(getComputedStyle(ancestor).display==="none")return false;
 }
 var style=getComputedStyle(node);
 if(style.visibility==="hidden" || style.visibility==="collapse" || style.pointerEvents==="none")return false;
 return true;
}
globalThis.__interactionAdvance=function(requireHandler){
 for(;;){
  if(__interactionIndex>=__interactionQueue.length || __interactionRevision!==__domMutations){
   if(__interactionRevision===__domMutations)return false;
   __interactionRevision=__domMutations;
   __interactionQueue=document.querySelectorAll("button,[role=button],input[type=button],input[type=submit],a[href]");
   __interactionQueue.sort((a,b)=>(a.localName==="a"?1:0)-(b.localName==="a"?1:0));
   __interactionIndex=0;
  }
  while(__interactionIndex<__interactionQueue.length){
   var node=__interactionQueue[__interactionIndex++];
   if(__interactionSeen.has(node))continue;
   if(!__interactionEligible(node))continue;
   if(requireHandler){
    var handler=false;
    for(var ancestor=node;ancestor;ancestor=ancestor.parentNode){
     if(typeof ancestor.onclick==="function" || ancestor.__listeners&&ancestor.__listeners.click&&ancestor.__listeners.click.length){handler=true;break;}
    }
    if(!handler)continue;
   }
   __interactionSeen.add(node);
   var event=new Event("click",{bubbles:true,cancelable:true,composed:true});
   event.button=0;event.buttons=0;event.detail=1;event.view=window;
   node.dispatchEvent(event);
   return true;
  }
  if(requireHandler){__interactionIndex=0;return false;}
 }
};
`
