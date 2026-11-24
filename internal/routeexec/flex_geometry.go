package routeexec

// Single-line flex layout uses independent intrinsic contributions instead of
// asking a child for the frame that is currently being computed. Unknown text,
// wrapping, baselines and reverse directions remain explicit dependencies.
const flexGeometrySrc = `
var __flexLayouts=new Map();
function __flexMargins(node,width){var out={};for(const side of ["left","right","top","bottom"]){var value=__geometryStyle(node,"margin-"+side);out[side]=value==="auto"?null:__flowLength(value,width);}return out;}
function __flexDimension(node,axis,value,extra,reference){return __flowLength(value,reference)+(__geometryStyle(node,"box-sizing")==="content-box"?extra:0);}
function __flexBound(node,axis,prefix,extra,reference){var value=__geometryStyle(node,prefix+axis);if(value==="auto"||value==="none")return prefix==="max-"?Infinity:extra;return Math.max(extra,__flexDimension(node,axis,value,extra,reference));}
function __naturalHeight(node,width,parentWidth=width){
 return __flowGuard("natural-height:"+(node.__styleId||(node.__styleId=++__styleNodeId)),()=>{
  var edges=__flowEdges(node,parentWidth),extra=edges.top+edges.bottom,value=__geometryStyle(node,"height"),height;
  if(value!=="auto")height=__flexDimension(node,"height",value,extra);
  else if(node.childNodes.some(n=>n.nodeType===3&&n.data.trim())){var text=__intrinsicText(node);if(text.maximum>width-edges.left-edges.right)__geometryUnknown("flex text line wrapping");height=text.lineHeight+extra;}
  else if(/^(img|svg|canvas|video|input|select|textarea|button)$/.test(node.localName))__geometryUnknown("flex replaced intrinsic height");
  else if(__flowDisplay(node)==="flex")height=__flexSolve(node,width-edges.left-edges.right,edges).height+extra;
  else {if(!/^(block|flow-root)$/.test(__flowDisplay(node)))__geometryUnknown("flex intrinsic height layout");height=extra;for(const child of __flowChildren(node)){var contentWidth=width-edges.left-edges.right,margins=__flexMargins(child,contentWidth);if(margins.top||margins.bottom)__geometryUnknown("intrinsic collapsing margins");var childWidth=__geometryStyle(child,"width"),ce=__flowEdges(child,contentWidth);childWidth=childWidth==="auto"?width-edges.left-edges.right-(margins.left||0)-(margins.right||0):__flexDimension(child,"width",childWidth,ce.left+ce.right,width-edges.left-edges.right);height+=__naturalHeight(child,childWidth,contentWidth);}}
  return __flowClamp(node,"height",height,extra);
 },node,"flex intrinsic height");
}
function __flexSolve(node,width,knownEdges,assignedHeight){
 var cached=__flexLayouts.get(node);if(cached&&cached.width===width&&cached.assignedHeight===assignedHeight)return cached.layout;
 return __flowGuard("flex:"+(node.__styleId||(node.__styleId=++__styleNodeId)),()=>{
  var direction=__geometryStyle(node,"flex-direction"),row=direction==="row";
  if(!/^(row|column)$/.test(direction)||__geometryStyle(node,"flex-wrap")!=="nowrap")__geometryUnknown("flex wrap or reverse direction");
  var children=__flowChildren(node).map((child,index)=>({child,index,order:Number(__geometryStyle(child,"order"))}));
  if(children.some(item=>!Number.isInteger(item.order)))__geometryUnknown("flex order");children.sort((a,b)=>a.order-b.order||a.index-b.index);
  var ownEdges=knownEdges||__flowEdges(node,width),ownExtra=ownEdges.top+ownEdges.bottom,declaredHeight=__geometryStyle(node,"height"),height=assignedHeight!==undefined?assignedHeight-ownExtra:declaredHeight==="auto"?undefined:__flexDimension(node,"height",declaredHeight,ownExtra)-ownExtra;
  if(height!==undefined)height=__flowClamp(node,"height",height+ownExtra,ownExtra)-ownExtra;
  var available=row?width:height,mainAxis=row?"width":"height",start=row?"left":"top",end=row?"right":"bottom",crossStart=row?"top":"left",crossEnd=row?"bottom":"right",gapValue=__geometryStyle(node,row?"column-gap":"row-gap"),gap;
  if(gapValue.includes("%")){if(available===undefined)gap=0;else gap=__flowLength(gapValue,available);}else gap=__flowLength(gapValue);
  if(gap<0)__geometryUnknown("negative flex gap");
  var items=children.map(entry=>{
   var child=entry.child,edges=__flowEdges(child,width),extra=row?edges.left+edges.right:edges.top+edges.bottom,margins=__flexMargins(child,width),basis=__geometryStyle(child,"flex-basis"),preferred=__geometryStyle(child,mainAxis),grow=Number(__geometryStyle(child,"flex-grow")),shrink=Number(__geometryStyle(child,"flex-shrink")),base;
   if(!Number.isFinite(grow)||grow<0||!Number.isFinite(shrink)||shrink<0)__geometryUnknown("invalid flex factor");
   var align=__geometryStyle(child,"align-self");if(align==="auto")align=__geometryStyle(node,"align-items");if(align==="normal")align="stretch";if(!/^(stretch|start|end|flex-start|flex-end|center)$/.test(align))__geometryUnknown("flex baseline or cross alignment");
   var crossWidth=width-(margins.left||0)-(margins.right||0),declaredWidth=__geometryStyle(child,"width");
   if(!row){if(declaredWidth!=="auto")crossWidth=__flexDimension(child,"width",declaredWidth,edges.left+edges.right,width);else if(align!=="stretch"||margins.left===null||margins.right===null)crossWidth=__intrinsicWidth(child,false,undefined,true)-(margins.left||0)-(margins.right||0);crossWidth=__flowClamp(child,"width",crossWidth,edges.left+edges.right,width);}
   if(basis==="auto"||basis.includes("%")&&available===undefined)basis=preferred;
   if(basis.includes("%")&&available===undefined)basis="auto";
   if(basis==="auto"||basis==="content")base=row?__intrinsicWidth(child,false,undefined,true)-(margins.left||0)-(margins.right||0):__naturalHeight(child,crossWidth,width);
   else base=__flexDimension(child,mainAxis,basis,extra,available);
   if(base<extra)__geometryUnknown("negative inner flex base");
   var minimum=__flexBound(child,mainAxis,"min-",extra,available),maximum=__flexBound(child,mainAxis,"max-",extra,available);
   if(__geometryStyle(child,"min-"+mainAxis)==="auto"&&!/^(auto|scroll|hidden)$/.test(__geometryStyle(child,row?"overflow-x":"overflow-y"))){
    if(shrink!==0||basis!==preferred||preferred==="auto"){
     var content=row?__intrinsicWidth(child,false,undefined,false,true)-(margins.left||0)-(margins.right||0):__naturalHeight(child,crossWidth,width);
     if(preferred!=="auto"&&!(preferred.includes("%")&&available===undefined))content=Math.min(content,__flexDimension(child,mainAxis,preferred,extra,available));minimum=Math.min(content,maximum);
    }
   }
   minimum=Math.max(extra,minimum);maximum=Math.max(minimum,maximum);
   var hypothetical=Math.max(minimum,Math.min(maximum,base));return {node:child,edges,extra,margins,align,crossWidth,base,grow,shrink,minimum,maximum,hypothetical,target:base,frozen:false};
  });
  var gaps=Math.max(0,items.length-1)*gap,outer=items.reduce((sum,item)=>sum+(item.margins[start]||0)+(item.margins[end]||0),0);
  if(available===undefined){if(__geometryStyle(node,"min-height")!=="auto"||__geometryStyle(node,"max-height")!=="none")__geometryUnknown("indefinite flex height constraints");available=items.reduce((sum,item)=>sum+item.hypothetical,0)+gaps+outer;}
  var growing=items.reduce((sum,item)=>sum+item.hypothetical,0)+gaps+outer<available;
  for(const item of items)if((growing?item.grow:item.shrink)===0||(growing?item.base>item.hypothetical:item.base<item.hypothetical)){item.frozen=true;item.target=item.hypothetical;}
  function freeSpace(){return available-gaps-outer-items.reduce((sum,item)=>sum+(item.frozen?item.target:item.base),0);}
  var initialFree=freeSpace();
  for(var round=0;items.some(item=>!item.frozen);round++){
   if(round>items.length)__geometryUnknown("flex freeze convergence");var active=items.filter(item=>!item.frozen),free=freeSpace(),factors=active.reduce((sum,item)=>sum+(growing?item.grow:item.shrink),0);
   if(factors<1&&Math.abs(initialFree*factors)<Math.abs(free))free=initialFree*factors;
   var scaled=active.reduce((sum,item)=>sum+item.shrink*(item.base-item.extra),0),violation=0;
   for(const item of active){var proposed=growing?item.base+free*item.grow/factors:scaled?item.base-Math.abs(free)*item.shrink*(item.base-item.extra)/scaled:item.base;item.target=Math.max(item.minimum,Math.min(item.maximum,proposed));item.violation=item.target-proposed;violation+=item.violation;}
   for(const item of active)if(Math.abs(violation)<1e-7||violation>0&&item.violation>0||violation<0&&item.violation<0)item.frozen=true;
  }
  var cross=row?height:width;
  for(const item of items){
   // A definite single-line cross size determines stretched auto heights.
   // Reading natural height here adds content dependencies that cannot affect
   // the assigned border box. Auto margins and other alignments still need it.
   var stretched=row&&cross!==undefined&&item.align==="stretch"&&item.margins.top!==null&&item.margins.bottom!==null&&__geometryStyle(item.node,"height")==="auto"&&!/^(img|svg|canvas|video|input|select|textarea|button)$/.test(item.node.localName);
   item.cross=stretched?__flowClamp(item.node,"height",Math.max(0,cross-item.margins.top-item.margins.bottom),item.edges.top+item.edges.bottom):row?__naturalHeight(item.node,item.target,width):item.crossWidth;
  }
  if(cross===undefined){cross=items.reduce((max,item)=>Math.max(max,item.cross+(item.margins[crossStart]||0)+(item.margins[crossEnd]||0)),0);cross=__flowClamp(node,"height",cross+ownExtra,ownExtra)-ownExtra;}
  var free=available-gaps-outer-items.reduce((sum,item)=>sum+item.target,0),autoCount=items.reduce((sum,item)=>sum+Number(item.margins[start]===null)+Number(item.margins[end]===null),0);
  for(const item of items)for(const side of [start,end])if(item.margins[side]===null)item.margins[side]=autoCount&&free>0?free/autoCount:0;
  if(autoCount&&free>0)free=0;
  var justify=__geometryStyle(node,"justify-content"),offset=0,between=gap;
  if(/^(normal|start|flex-start)$/.test(justify)){}else if(justify==="center")offset=free/2;else if(/^(end|flex-end)$/.test(justify))offset=free;else if(justify==="space-between"){if(items.length>1&&free>0)between+=free/(items.length-1);}else if(justify==="space-around"||justify==="space-evenly"){if(free>0&&items.length){var unit=free/(justify==="space-around"?items.length:items.length+1);between+=unit;offset=justify==="space-around"?unit/2:unit;}else offset=free/2;}else __geometryUnknown("flex main alignment "+justify);
  var placements=new Map();
  for(const item of items){
   offset+=item.margins[start];var before=item.margins[crossStart],after=item.margins[crossEnd],auto=Number(before===null)+Number(after===null),remaining=cross-item.cross-(before||0)-(after||0),crossOffset;
   if(auto){if(remaining>0){if(before===null)before=remaining/auto;if(after===null)after=remaining/auto;}else {if(before===null)before=0;if(after===null)after=remaining;}crossOffset=before;}
   else {crossOffset=before;if(item.align==="stretch"&&__geometryStyle(item.node,row?"height":"width")==="auto"){item.cross=__flowClamp(item.node,row?"height":"width",Math.max(0,cross-before-after),row?item.edges.top+item.edges.bottom:item.edges.left+item.edges.right,row?undefined:width);}else if(item.align==="center")crossOffset+=remaining/2;else if(/^(end|flex-end)$/.test(item.align))crossOffset+=remaining;}
   item.margins[crossStart]=before||0;item.margins[crossEnd]=after||0;
   placements.set(item.node,{x:row?offset:crossOffset,y:row?crossOffset:offset,width:row?item.target:item.cross,height:row?item.cross:item.target,margins:item.margins});offset+=item.target+item.margins[end]+between;
  }
  var layout={placements,height:row?cross:available};__flexLayouts.set(node,{width,assignedHeight,layout});return layout;
 },node,"flex allocation");
}
function __flexLayout(node){var frame=__flowFrame(node);return __flexSolve(node,frame.contentWidth,frame.edges,frame.flexHeight!==undefined?frame.flexHeight:frame.gridHeight!==null&&__geometryStyle(node,"height")==="auto"?frame.gridHeight:undefined);}
`
