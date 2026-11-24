package routeexec

const intersectionObserverSrc = `
var __intersectionObservers=new Set(),__intersectionScheduled=false,__intersectionUnknown=new Map(),__intersectionRegistrations=0,__virtualScrollLimited=false;
function __intersectionSchedule(){if(__intersectionScheduled)return;__intersectionScheduled=true;setTimeout(()=>{__intersectionScheduled=false;for(const observer of __intersectionObservers)observer.__sample();},0);}
function __intersectionRect(a,b){var x=Math.max(a.left,b.left),y=Math.max(a.top,b.top),r=Math.min(a.right,b.right),d=Math.min(a.bottom,b.bottom);return {hit:r>=x&&d>=y,rect:new DOMRect(x,y,Math.max(0,r-x),Math.max(0,d-y))};}
class IntersectionObserver {
 constructor(callback,options={}){
  if(typeof callback!=="function")throw new TypeError("IntersectionObserver callback required");
  if(options.trackVisibility||options.scrollMargin)throw new TypeError("unsupported IntersectionObserver visibility or scroll margin");
  var root=options.root==null?null:options.root;if(root!==null&&!(root instanceof DOMElement)&&root!==document)throw new TypeError("invalid observer root");
  var margins=String(options.rootMargin||"0px").trim().split(/\s+/);if(margins.length>4||margins.some(v=>!/^[-+]?(?:\d*\.)?\d+(px|%)$/.test(v)))throw new SyntaxError("invalid rootMargin");
  margins=[margins[0],margins[1]||margins[0],margins[2]||margins[0],margins[3]||margins[1]||margins[0]];
  var thresholds=options.threshold===undefined?[0]:Array.isArray(options.threshold)?options.threshold:[options.threshold];thresholds=thresholds.map(Number);if(thresholds.some(t=>!Number.isFinite(t)||t<0||t>1))throw new RangeError("invalid threshold");thresholds=[...new Set(thresholds)].sort((a,b)=>a-b);if(!thresholds.length)thresholds=[0];
  Object.defineProperties(this,{root:{value:root},rootMargin:{value:margins.join(" ")},thresholds:{value:Object.freeze(thresholds)}});
  this.__callback=callback;this.__targets=new Map();this.__records=[];this.__margins=margins;
 }
 observe(target){if(!(target instanceof DOMElement))throw new TypeError("observe requires Element");if(this.__targets.has(target))return;if(!__intersectionObservers.has(this)&&__intersectionObservers.size>=256||__intersectionRegistrations>=4096)throw new RangeError("intersection registration limit");this.__targets.set(target,null);__intersectionRegistrations++;__intersectionObservers.add(this);__geometryObservation("observe",target,this);__intersectionSchedule();}
 unobserve(target){if(this.__targets.delete(target)){__intersectionRegistrations--;__geometryObservation("unobserve",target,this);}this.__clearUnknown(target);if(!this.__targets.size)__intersectionObservers.delete(this);}
 disconnect(){for(const target of this.__targets.keys()){__geometryObservation("disconnect",target,this);this.__clearUnknown(target);}__intersectionRegistrations-=this.__targets.size;this.__targets.clear();__intersectionObservers.delete(this);}
 __clearUnknown(target){var pending=__intersectionUnknown.get(this);if(pending){pending.delete(target);if(!pending.size)__intersectionUnknown.delete(this);}}
 takeRecords(){var records=this.__records;this.__records=[];return records;}
 __sample(){
  for(const [target,previous] of this.__targets){
   try {
    var box=__geometryBox(target),root=this.root===null||this.root===document?new DOMRect(0,0,innerWidth,innerHeight):__geometryClientBox(this.root);
    var eligible=box.box;if(this.root&&this.root!==document&&(!this.root.contains(target)||/^(fixed|absolute)$/.test(__geometryStyle(target,"position"))))eligible=false;
    var m=this.__margins.map(v=>parseFloat(v)*(v.endsWith("%")?root.width/100:1)),bounds=new DOMRect(root.x-m[3],root.y-m[0],Math.max(0,root.width+m[1]+m[3]),Math.max(0,root.height+m[0]+m[2]));
    var intersection=__intersectionRect(box.rect,bounds);if(!eligible)intersection={hit:false,rect:new DOMRect()};
    intersection=__geometryClip(target,intersection,this.root);
    var area=box.rect.width*box.rect.height,ratio=area?intersection.rect.width*intersection.rect.height/area:intersection.hit?1:0,index=this.thresholds.filter(t=>ratio>=t).length;
    this.__clearUnknown(target);
    if(!previous||previous.index!==index||previous.hit!==intersection.hit){this.__records.push({time:performance.now(),target,rootBounds:bounds,boundingClientRect:box.rect,intersectionRect:intersection.rect,isIntersecting:intersection.hit,intersectionRatio:ratio});this.__targets.set(target,{index,hit:intersection.hit});}
   }catch(error){if(!String(error).includes("virtual geometry unavailable"))throw error;if(!__intersectionUnknown.has(this))__intersectionUnknown.set(this,new Map());__intersectionUnknown.get(this).set(target,String(error));}
  }
  var entries=this.takeRecords();if(entries.length){for(const entry of entries)__geometryObservation("callback_dispatch",entry.target,this,{isIntersecting:entry.isIntersecting,intersectionRatio:entry.intersectionRatio});this.__callback(entries,this);}
 }
}
globalThis.IntersectionObserver=window.IntersectionObserver=IntersectionObserver;
function __intersectionPending(){var count=__virtualScrollLimited?1:0;for(const pending of __intersectionUnknown.values())count+=pending.size;return count;}
function __intersectionAdvance(){
 for(const observer of __intersectionObservers){for(const target of observer.__targets.keys()){
  try{if(__geometryStyle(target,"position")==="fixed")continue;var box=__geometryBox(target);if(!box.box)continue;
   var scrollRoot=observer.root&&observer.root!==document?observer.root:null;for(var parent=target.parentElement;!scrollRoot&&parent;parent=parent.parentElement)if(/^(auto|scroll)$/.test(__geometryStyle(parent,"overflow-y")))scrollRoot=parent;
   if(scrollRoot){var bounds=__geometryClientBox(scrollRoot);if(box.rect.top<bounds.bottom&&box.rect.bottom>=bounds.top)continue;var y=Math.max(0,Math.floor(scrollRoot.scrollTop+box.rect.top-bounds.top)),key="element:"+(scrollRoot.__styleId||(scrollRoot.__styleId=++__styleNodeId))+":"+y;if(__virtualVisited.has(key))continue;__virtualVisited.add(key);if(__virtualScrollSteps>=32){__virtualScrollLimited=true;return false;}var previous=scrollRoot.scrollTop;scrollRoot.scrollTo(scrollRoot.scrollLeft,y);if(scrollRoot.scrollTop!==previous){__virtualScrollSteps++;return true;}continue;}
   if(box.rect.top<innerHeight&&box.rect.bottom>=0)continue;
   var y=Math.max(0,Math.floor(box.rect.top+__virtualScrollY)),key="0:"+y;if(__virtualVisited.has(key))continue;if(__virtualScrollSteps>=32){__virtualScrollLimited=true;return false;}__virtualVisited.add(key);__virtualScrollSteps++;scrollTo(0,y);return true;
  }catch(error){if(!String(error).includes("virtual geometry unavailable"))throw error;}
 }}return false;
}
`
