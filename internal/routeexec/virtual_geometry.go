package routeexec

// Resolve explicit pixel positioned boxes only. Unsupported layout must not
// fabricate geometry or trigger prefetches.
const virtualGeometrySrc = `
function __virtualInitialStyle(node,name){
 if(name==="clip-path"||name==="mask-image")return "none";
 if(/^(grid-auto-flow)$/.test(name))return "row";if(/^(grid-auto-rows|grid-auto-columns|grid-column-start|grid-column-end|grid-row-start|grid-row-end|grid-area|align-self|justify-self)$/.test(name))return "auto";if(name==="align-content"||name==="justify-items")return "normal";
 if(name==="container-type")return "normal";if(name==="container-name")return "none";
 if(name==="contain-intrinsic-size"||name==="contain-intrinsic-width")return "none";
 if(name==="float"||name==="clear")return "none";if(name==="writing-mode")return "horizontal-tb";
 var layoutDefaults={"flex-direction":"row","flex-wrap":"nowrap","justify-content":"normal","align-items":"stretch","flex-grow":"0","flex-shrink":"1","flex-basis":"auto",order:"0","grid-column":"auto","grid-row":"auto","grid-template-columns":"none","grid-template-rows":"none","row-gap":"0px","column-gap":"0px"};if(name in layoutDefaults)return layoutDefaults[name];
 if(/^(filter|perspective|contain|will-change)$/.test(name))return "none";
 if(name==="content-visibility")return "visible";
 if(name==="font-size")return "16px";
 if(/^(translate|rotate|scale)$/.test(name))return "none";
 if(name==="zoom")return "1";
 if(/^(width|height|top|left|right|bottom|min-width|min-height)$/.test(name))return "auto";
 if(/^(max-width|max-height)$/.test(name))return "none";
 if(name==="box-sizing")return "content-box";
 if(/^border-.*-style$/.test(name))return "none";
 if(/^border-.*-width$/.test(name))return "medium";
 if(/^margin-/.test(name)){if(node.localName==="body")return "8px";if(/^(p|h[1-6]|ul|ol|blockquote|pre|figure|dl|dd)$/.test(node.localName))__geometryUnknown("user-agent margins "+node.localName);return "0px";}
 return __styleDefault(node,name);
}
class DOMRectReadOnly {
 constructor(x=0,y=0,width=0,height=0){this.x=Number(x);this.y=Number(y);this.width=Number(width);this.height=Number(height);}
 get top(){return Math.min(this.y,this.y+this.height)}get bottom(){return Math.max(this.y,this.y+this.height)}
 get left(){return Math.min(this.x,this.x+this.width)}get right(){return Math.max(this.x,this.x+this.width)}
 toJSON(){return {x:this.x,y:this.y,width:this.width,height:this.height,top:this.top,right:this.right,bottom:this.bottom,left:this.left}}
 static fromRect(r={}){return new this(r.x,r.y,r.width,r.height)}
}
class DOMRect extends DOMRectReadOnly {}
globalThis.DOMRect=window.DOMRect=DOMRect;globalThis.DOMRectReadOnly=window.DOMRectReadOnly=DOMRectReadOnly;
var __virtualScrollX=0,__virtualScrollY=0,__virtualScrollSteps=0,__virtualVisited=new Set();
function __geometryUnknown(reason,details){__reportLayoutFailure(reason,details);var error=new TypeError("virtual geometry unavailable: "+reason);Object.defineProperty(error,"__basecrawlerGeometry",{value:true});throw error;}
function __geometryStyle(node,name){try{var value=__styleResolve(node,name,[],true);if(/^overflow-[xy]$/.test(name)&&(value==="visible"||value==="clip")){var other=__styleResolve(node,name==="overflow-x"?"overflow-y":"overflow-x",[],true);if(other!=="visible"&&other!=="clip")value=value==="visible"?"auto":"hidden";}return value;}catch(error){if(String(error).includes("computed-style:")&&!String(error).includes("stylesheet dependency"))__geometryUnknown(String(error));throw error;}}
function __geometryLength(value){if(!/^[-+]?(?:0(?:\.0+)?|(?:\d*\.)?\d+px)$/.test(value))__geometryUnknown("length "+value);return Number(value.replace(/px$/,""));}
function __geometryClamp(node,axis,size,extra){for(const kind of ["max","min"]){var value=__geometryStyle(node,kind+"-"+axis);if(value==="none"||value==="auto")continue;var limit=__geometryLength(value);if(limit<0)__geometryUnknown("negative size limit");if(__geometryStyle(node,"box-sizing")==="content-box")limit+=extra;size=kind==="max"?Math.min(size,limit):Math.max(size,limit);}return Math.max(size,extra);}
function __geometryBox(node){
 var previous=__geometryRead;
 if(!previous && typeof __reportLayoutBlocker==="function")__geometryRead={target:__geometryOrigin(node)};
 try{return __geometryBoxImpl(node);}finally{__geometryRead=previous;}
}
function __geometryBoxImpl(node){
 __stylePrepare();if(!node.isConnected)return {rect:new DOMRect(),box:false};
 if(__geometryStyle(node,"display")==="contents")return {rect:new DOMRect(),box:false};
 for(var n=node;n;n=n.parentElement){if(__geometryStyle(n,"display")==="none")return {rect:new DOMRect(),box:false};for(const property of ["transform","translate","rotate","scale"]){if(__geometryStyle(n,property)!=="none")__geometryUnknown("transformed ancestor");}if(!/^(1|normal|100%)$/.test(__geometryStyle(n,"zoom")))__geometryUnknown("zoom");if(__geometryStyle(n,"content-visibility")!=="visible"||__geometryStyle(n,"contain")!=="none")__geometryUnknown("containment layout");if(__geometryStyle(n,"clip-path")!=="none"||__geometryStyle(n,"mask-image")!=="none")__geometryUnknown("clip path or mask");}
 var position=__geometryStyle(node,"position");if(position==="static"||position==="relative"||position==="sticky")__geometryUnknown("normal-flow, flex and grid layout unsupported");if(position!=="fixed"&&position!=="absolute")__geometryUnknown("normal-flow or containing-block layout");
 // A fixed box can use the viewport only when no ancestor changes its containing block.
 for(var n=node.parentElement;n;n=n.parentElement){if(position==="absolute"&&__geometryStyle(n,"position")!=="static")__geometryUnknown("positioned containing block");for(const property of ["filter","perspective","contain","will-change","content-visibility"]){var raw=__geometryStyle(n,property);if(raw!=="none"&&raw!=="auto"&&raw!=="visible")__geometryUnknown("containing block "+property);}}
 var width=__geometryLength(__geometryStyle(node,"width")),height=__geometryLength(__geometryStyle(node,"height"));
 if(width<0||height<0)__geometryUnknown("negative dimensions");
 for(const side of ["top","right","bottom","left"]){if(__geometryLength(__geometryStyle(node,"margin-"+side))!==0)__geometryUnknown("fixed margins");}
 var extraX=0,extraY=0;for(const side of ["top","right","bottom","left"]){var padding=__geometryLength(__geometryStyle(node,"padding-"+side)),border=0;if(!/^(none|hidden)$/.test(__geometryStyle(node,"border-"+side+"-style")))border=__geometryLength(__geometryStyle(node,"border-"+side+"-width"));if(side==="top"||side==="bottom")extraY+=padding+border;else extraX+=padding+border;}
 var sizing=__geometryStyle(node,"box-sizing");if(sizing==="content-box"){width+=extraX;height+=extraY;}else if(sizing!=="border-box")__geometryUnknown("box sizing");
 width=__geometryClamp(node,"width",width,extraX);height=__geometryClamp(node,"height",height,extraY);
 var left=__geometryStyle(node,"left"),top=__geometryStyle(node,"top");
 var x=left==="auto"?innerWidth-__geometryLength(__geometryStyle(node,"right"))-width:__geometryLength(left);
 var y=top==="auto"?innerHeight-__geometryLength(__geometryStyle(node,"bottom"))-height:__geometryLength(top);
 if(position==="absolute"){x-=__virtualScrollX;y-=__virtualScrollY;}
 return {rect:new DOMRect(x,y,width,height),box:true};
}
DOMElement.prototype.getBoundingClientRect=function(){return __geometryBox(this).rect;};
DOMElement.prototype.getClientRects=function(){var box=__geometryBox(this);return box.box?[box.rect]:[];};
for(const target of new Set([window,globalThis])){for(const name of ["scrollX","pageXOffset"])Object.defineProperty(target,name,{get:()=>__virtualScrollX});for(const name of ["scrollY","pageYOffset"])Object.defineProperty(target,name,{get:()=>__virtualScrollY});}
window.scrollTo=globalThis.scrollTo=function(x,y){if(typeof x==="object"){y=x.top;x=x.left;}x=Number(x||0);y=Number(y||0);if(!Number.isFinite(x)||!Number.isFinite(y))return;if(x===__virtualScrollX&&y===__virtualScrollY)return;__virtualScrollX=Math.max(0,x);__virtualScrollY=Math.max(0,y);window.dispatchEvent(new Event("scroll"));__intersectionSchedule();};
window.scrollBy=globalThis.scrollBy=function(x,y){if(typeof x==="object"){y=x.top;x=x.left;}scrollTo(__virtualScrollX+Number(x||0),__virtualScrollY+Number(y||0));};
`
