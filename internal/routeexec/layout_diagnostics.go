package routeexec

const layoutDiagnosticsSrc = `
var __flowStack=[],__geometryRead=null;
function __geometryOrigin(node){return {tag:node.localName,id:node.id,classes:(node.getAttribute("class")||"").slice(0,600),href:node.getAttribute("href")};}
var __geometryEventSequence=0;
function __geometryObservation(action,target,observer,details){if(typeof __reportGeometryEvent!=="function")return;__reportGeometryEvent(JSON.stringify({sequence:++__geometryEventSequence,action,target:__geometryOrigin(target),rootMargin:observer.rootMargin,thresholds:observer.thresholds,details:details||null,stack:String(new Error().stack||"").slice(0,4000)}));}
function __reportLayoutFailure(reason,details){
 if(typeof __reportLayoutBlocker!=="function")return;
 var properties=["display","position","width","height","min-width","max-width","grid-template-columns","grid-template-rows","grid-auto-columns","grid-auto-rows","font-family","font-size","font-weight","font-style","font-kerning","font-variant-ligatures","letter-spacing","word-spacing","text-transform","line-height","white-space","flex-direction","flex-wrap","flex-grow","flex-shrink","flex-basis","justify-content","align-items","align-self","order"],dependencies=[];
 for(const entry of __flowStack.slice(-16)){
  var node=entry.node;if(!node)continue;var cache=__styleResolved.get(node),evidence=__styleEvidenceMap.get(node),styles={};
  for(const name of properties){var key="specified:"+name;if(cache&&cache.version===__domMutations&&cache.values.has(key))styles[name]={value:cache.values.get(key),rule:evidence&&evidence.version===__domMutations?evidence.values.get(name)||null:null};}
  var path=[],parent=node;for(var i=0;parent&&i<8;i++,parent=parent.parentElement)path.push(parent.localName+(parent.id?"#"+parent.id:""));
  dependencies.push({phase:entry.phase,node_id:node.__styleId||null,tag:node.localName,id:node.id,classes:(node.getAttribute("class")||"").slice(0,600),dom_path:path.reverse().join(" > "),styles});
 }
 var category=/cyclic/.test(reason)?"dependency_cycle":/font|text|shaping/.test(reason)?"font_or_text_input":/limit/.test(reason)?"execution_limit":"layout_algorithm";
 var root=__flowStack[0],target=root&&root.node;
 var origin=target?{phase:root.phase,tag:target.localName,id:target.id,classes:(target.getAttribute("class")||"").slice(0,600)}:null;
 __reportLayoutBlocker(JSON.stringify({reason,category,details:details||null,origin,geometry_read:__geometryRead,call_stack:String(new Error().stack||"").slice(0,12000),dependencies}));
}
`
