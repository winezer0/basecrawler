package routeexec

// Deliver measured size changes through the existing bounded task queue. Layout
// dependencies remain pending per target rather than aborting application setup.
const resizeObserverSrc = `
var __resizeObservers=new Set(),__resizeScheduled=false,__resizeRegistrations=0;
function __resizeObservation(action,target,details){if(typeof __reportResizeEvent==="function")__reportResizeEvent(JSON.stringify({action,target:__geometryOrigin(target),details:details||null,stack:String(new Error().stack||"").slice(0,4000)}));}
function __resizeSchedule(){if(__resizeScheduled||!__resizeObservers.size)return;__resizeScheduled=true;setTimeout(()=>{__resizeScheduled=false;for(const observer of Array.from(__resizeObservers))observer.__sample();},0);}
function __resizeEntry(target){
 var box=__geometryBox(target),rect=box.rect,padding={},border={};
 if(box.box){
  if(target.namespaceURI!=="http://www.w3.org/1999/xhtml")__geometryUnknown("resize non-HTML box");
  if(__geometryStyle(target,"display")==="inline")__geometryUnknown("resize inline box");
  if(__geometryStyle(target,"writing-mode")!=="horizontal-tb")__geometryUnknown("resize writing mode");
  for(const side of ["top","right","bottom","left"]){padding[side]=__geometryLength(__geometryStyle(target,"padding-"+side));border[side]=/^(none|hidden)$/.test(__geometryStyle(target,"border-"+side+"-style"))?0:__geometryLength(__geometryStyle(target,"border-"+side+"-width"));}
  for(const axis of ["x","y"])if(/^(scroll|auto)$/.test(__geometryStyle(target,"overflow-"+axis)))__geometryUnknown("resize scrollbar allocation");
 }else for(const side of ["top","right","bottom","left"])padding[side]=border[side]=0;
 var width=Math.max(0,rect.width-padding.left-padding.right-border.left-border.right),height=Math.max(0,rect.height-padding.top-padding.bottom-border.top-border.bottom);
 function size(w,h){return Object.freeze([Object.freeze({inlineSize:w,blockSize:h})]);}
 return Object.freeze({target,contentRect:Object.freeze(new DOMRectReadOnly(padding.left,padding.top,width,height)),contentBoxSize:size(width,height),borderBoxSize:size(rect.width,rect.height),devicePixelContentBoxSize:size(Math.round(width*devicePixelRatio),Math.round(height*devicePixelRatio))});
}
class ResizeObserver {
 constructor(callback){if(typeof callback!=="function")throw new TypeError("ResizeObserver callback required");this.__callback=callback;this.__targets=new Map();this.__unknown=new Map();}
 observe(target,options={}){
  if(!(target instanceof DOMElement))throw new TypeError("observe requires Element");
  var box=options.box===undefined?"content-box":String(options.box);if(!["content-box","border-box","device-pixel-content-box"].includes(box))throw new TypeError("invalid resize box");
  if(!this.__targets.has(target)){if(__resizeRegistrations>=4096||!__resizeObservers.has(this)&&__resizeObservers.size>=256)throw new RangeError("resize registration limit");__resizeRegistrations++;}
  this.__targets.set(target,{box,width:0,height:0});this.__unknown.delete(target);__resizeObservers.add(this);__resizeObservation("observe",target,{box});__resizeSchedule();
 }
 unobserve(target){if(!(target instanceof DOMElement))throw new TypeError("unobserve requires Element");if(this.__targets.delete(target)){__resizeRegistrations--;__resizeObservation("unobserve",target);}this.__unknown.delete(target);if(!this.__targets.size)__resizeObservers.delete(this);}
 disconnect(){for(const target of Array.from(this.__targets.keys()))this.unobserve(target);}
 __sample(){
  var entries=[];
  for(const [target,previous] of this.__targets){
   try{
    var entry=__resizeEntry(target),size=entry[previous.box==="border-box"?"borderBoxSize":previous.box==="device-pixel-content-box"?"devicePixelContentBoxSize":"contentBoxSize"][0];this.__unknown.delete(target);
    if(size.inlineSize!==previous.width||size.blockSize!==previous.height){previous.width=size.inlineSize;previous.height=size.blockSize;entries.push(entry);}
   }catch(error){if(!error||!error.__basecrawlerGeometry)throw error;if(this.__unknown.get(target)!==String(error))__resizeObservation("layout_pending",target,{reason:String(error)});this.__unknown.set(target,String(error));}
  }
  if(entries.length){for(const entry of entries)__resizeObservation("callback_dispatch",entry.target,{width:entry.contentRect.width,height:entry.contentRect.height});this.__callback(entries,this);}
 }
}
globalThis.ResizeObserver=window.ResizeObserver=ResizeObserver;
function __resizePending(){var count=0;for(const observer of __resizeObservers)count+=observer.__unknown.size;return count;}
`
