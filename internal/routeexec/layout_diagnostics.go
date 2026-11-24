package routeexec

// Keep bounded target context without dependency trees, CSS dumps or stacks.
const layoutDiagnosticsSrc = `
var __geometryRead=null,__geometryEventSequence=0;
function __geometryOrigin(node){return {tag:node.localName,id:(node.id||"").slice(0,128),classes:(node.getAttribute("class")||"").slice(0,128),href:(node.getAttribute("href")||"").slice(0,512)};}
function __geometryObservation(action,target,observer,details){
 if(typeof __reportGeometryEvent!=="function")return;
 __reportGeometryEvent(JSON.stringify({sequence:++__geometryEventSequence,action,target:__geometryOrigin(target),rootMargin:observer.rootMargin,thresholds:observer.thresholds,details:details||null}));
}
function __reportLayoutFailure(reason,details){
 if(typeof __reportLayoutBlocker!=="function")return;
 __reportLayoutBlocker(JSON.stringify({reason:String(reason).slice(0,512),category:"unsupported_layout",geometry_read:__geometryRead||(details&&details.target?{target:details.target}:null)}));
}
`
