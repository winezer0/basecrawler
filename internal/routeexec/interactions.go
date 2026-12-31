package routeexec

// Only observed DOM nodes are replayed, once per VM. Every callback runs inside
// the existing interrupt/deadline and task pump. No network occurs in the VM.
const interactionSrc = nativeFormSubmitSrc + `
var __interactionSeen=new WeakSet(),__interactionQueue=[],__interactionIndex=0,__interactionRevision=-1;
var __interactionNavigations=new Set();
var __interactionNavigationIntents=new Map(),__interactionNavigationActions=new Set();
function __interactionNavigationKey(target){
 try{var url=new URL(target,document.baseURI||location.href);if(url.protocol!=="http:"&&url.protocol!=="https:")return null;return url.href;}catch(_){return null;}
}
var __initialInteractionNavigation=__interactionNavigationKey(location.href);
function __interactionNavigationAction(node,target){
 var attributes=Array.from(node.attributes).map(a=>[a.name,a.value]).sort((a,b)=>a[0].localeCompare(b[0]));
 var handlers=[];
 for(var ancestor=node;ancestor;ancestor=ancestor.parentNode){
  var listeners=[ancestor.onclick].concat(ancestor.__listeners&&ancestor.__listeners.click||[]);
  for(var listener of listeners){
   var fn=typeof listener==="function"?listener:listener&&listener.callback;
   if(typeof fn!=="function")continue;
   if(typeof fn.value==="function")fn=fn.value;
   var source=Function.prototype.toString.call(fn);if(source.length>2048)return null;handlers.push(source);
  }
 }
 var action=JSON.stringify([target,attributes,node.textContent,handlers]);
 return action.length<=8192?action:null;
}
function __interactionRecordNavigation(target){
 __interactionNavigations.add(target);
 var action=__interactionNavigationIntents.get(target);
 if(action)__interactionNavigationActions.add(action);
}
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
   try{if(!__interactionEligible(node))continue;}catch(error){
    // Only the crawler's visibility probe may defer this node. Business
    // style reads still throw; no click or stylesheet load is synthesized.
    if(String(error).includes("stylesheet excluded by policy:")&&typeof __deferExcludedStyleInteraction==="function"&&__deferExcludedStyleInteraction())continue;
    throw error;
   }
   var navigation=null,action=null,href=node.localName==="a"?node.getAttribute("href"):null;
   if(href&&href.charAt(0)!=="#"&&node.getAttribute("role")!=="button"){
    navigation=__interactionNavigationKey(href);
    if(navigation){
     action=__interactionNavigationAction(node,navigation);
     if(action&&__interactionNavigations.has(navigation)&&__interactionNavigationActions.has(action))continue;
    }
   }
   if(requireHandler){
    var handler=false;
    for(var ancestor=node;ancestor;ancestor=ancestor.parentNode){
     if(typeof ancestor.onclick==="function" || ancestor.__listeners&&ancestor.__listeners.click&&ancestor.__listeners.click.length){handler=true;break;}
    }
    if(!handler)continue;
   }
   __interactionSeen.add(node);
   if(action)__interactionNavigationIntents.set(navigation,action);
   var event=new Event("click",{bubbles:true,cancelable:true,composed:true});
   event.button=0;event.buttons=0;event.detail=1;event.view=window;
   node.dispatchEvent(event);
   if(!event.defaultPrevented){
    var type=String(node.getAttribute("type")||"").toLowerCase();
    var submitter=node.localName==="button"&&(type===""||type==="submit")||node.localName==="input"&&(type==="submit"||type==="image");
    if(submitter){
     var form=null,formId=node.getAttribute("form");
     if(formId){for(var candidate of document.querySelectorAll("form")){if(candidate.getAttribute("id")===formId){form=candidate;break;}}}
     else for(var parent=node.parentElement;parent;parent=parent.parentElement){if(parent.localName==="form"){form=parent;break;}}
     if(form){var submitEvent=new Event("submit",{bubbles:true,cancelable:true});submitEvent.submitter=node;form.dispatchEvent(submitEvent);if(!submitEvent.defaultPrevented)__captureNativeForm(form,node);}
    }
   }
   return true;
  }
  if(requireHandler){__interactionIndex=0;return false;}
 }
};
`
