package routeexec

// Only observed DOM nodes are replayed, once per VM. Every callback runs inside
// the existing interrupt/deadline and task pump. No network occurs in the VM.
const interactionSrc = `
var __interactionSeen=new WeakSet(),__interactionQueue=[],__interactionIndex=0,__interactionRevision=-1;
globalThis.__interactionAdvance=function(){
 for(;;){
  if(__interactionIndex>=__interactionQueue.length){
   if(__interactionRevision===__domMutations)return false;
   __interactionRevision=__domMutations;
   __interactionQueue=document.querySelectorAll("button,[role=button],input[type=button],input[type=submit],a[href]");
   __interactionIndex=0;
  }
  while(__interactionIndex<__interactionQueue.length){
   var node=__interactionQueue[__interactionIndex++];
   if(__interactionSeen.has(node))continue;
   if(!node.isConnected || node.hasAttribute("disabled") || node.hasAttribute("hidden") || node.getAttribute("aria-disabled")==="true")continue;
   __interactionSeen.add(node);
   var event=new Event("click",{bubbles:true,cancelable:true,composed:true});
   event.button=0;event.buttons=0;event.detail=1;event.view=window;
   node.dispatchEvent(event);
   return true;
  }
 }
};
`
