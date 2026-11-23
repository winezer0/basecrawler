package routeexec

const scrollGeometrySrc = `
function __geometryClientBox(node){var box=__geometryBox(node);if(!box.box)return box.rect;var borders={};for(const side of ["top","right","bottom","left"])borders[side]=/^(none|hidden)$/.test(__geometryStyle(node,"border-"+side+"-style"))?0:__geometryLength(__geometryStyle(node,"border-"+side+"-width"));return new DOMRect(box.rect.x+borders.left,box.rect.y+borders.top,Math.max(0,box.rect.width-borders.left-borders.right),Math.max(0,box.rect.height-borders.top-borders.bottom));}
function __geometryScrollExtent(node,axis){var root=__geometryClientBox(node),extent=axis==="y"?root.height:root.width;for(const child of __flowChildren(node)){var box=__geometryBox(child);if(box.box)extent=Math.max(extent,axis==="y"?box.rect.bottom-root.top+(node.__scrollTop||0):box.rect.right-root.left+(node.__scrollLeft||0));}return Math.ceil(extent);}
function __geometryElementScroll(node,x,y){if(node===document.documentElement){scrollTo(x,y);return;}var box=__geometryClientBox(node),overflowX=__geometryStyle(node,"overflow-x"),overflowY=__geometryStyle(node,"overflow-y");x=/^(hidden|auto|scroll)$/.test(overflowX)?Math.min(Math.max(0,x),Math.max(0,__geometryScrollExtent(node,"x")-box.width)):0;y=/^(hidden|auto|scroll)$/.test(overflowY)?Math.min(Math.max(0,y),Math.max(0,__geometryScrollExtent(node,"y")-box.height)):0;if(x===(node.__scrollLeft||0)&&y===(node.__scrollTop||0))return;node.__scrollLeft=x;node.__scrollTop=y;node.dispatchEvent(new Event("scroll"));__intersectionSchedule();}
Object.defineProperties(DOMElement.prototype,{
 clientWidth:{get(){return this===document.documentElement?innerWidth:Math.floor(__geometryClientBox(this).width);}},
 clientHeight:{get(){return this===document.documentElement?innerHeight:Math.floor(__geometryClientBox(this).height);}},
 scrollWidth:{get(){return __geometryScrollExtent(this,"x");}},scrollHeight:{get(){return __geometryScrollExtent(this,"y");}},
 scrollTop:{get(){return this===document.documentElement?__virtualScrollY:this.__scrollTop||0;},set(value){__geometryElementScroll(this,this.scrollLeft,Number(value)||0);}},
 scrollLeft:{get(){return this===document.documentElement?__virtualScrollX:this.__scrollLeft||0;},set(value){__geometryElementScroll(this,Number(value)||0,this.scrollTop);}}
});
DOMElement.prototype.scrollTo=function(x,y){if(typeof x==="object"){y=x.top===undefined?this.scrollTop:x.top;x=x.left===undefined?this.scrollLeft:x.left;}__geometryElementScroll(this,Number(x)||0,Number(y)||0);};
DOMElement.prototype.scrollBy=function(x,y){if(typeof x==="object"){y=x.top;x=x.left;}this.scrollTo(this.scrollLeft+(Number(x)||0),this.scrollTop+(Number(y)||0));};
function __geometryClip(target,intersection,root){
 if(__geometryStyle(target,"position")==="fixed")return intersection;
 for(var parent=target.parentElement;parent&&parent!==root;parent=parent.parentElement){
  if(__geometryStyle(parent,"display")==="contents")continue;
  var overflowX=__geometryStyle(parent,"overflow-x"),overflowY=__geometryStyle(parent,"overflow-y");if(overflowX==="visible"&&overflowY==="visible")continue;
  if(__geometryStyle(target,"position")==="absolute")__geometryUnknown("absolute clipping containing block");
  var box=__geometryClientBox(parent),rect=intersection.rect,x=overflowX==="visible"?rect.left:Math.max(rect.left,box.left),y=overflowY==="visible"?rect.top:Math.max(rect.top,box.top),right=overflowX==="visible"?rect.right:Math.min(rect.right,box.right),bottom=overflowY==="visible"?rect.bottom:Math.min(rect.bottom,box.bottom);
  intersection={hit:intersection.hit&&right>=x&&bottom>=y,rect:new DOMRect(x,y,Math.max(0,right-x),Math.max(0,bottom-y))};
 }return intersection;
}
`
