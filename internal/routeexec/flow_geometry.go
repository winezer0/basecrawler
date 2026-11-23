package routeexec

// A dependency-driven box solver: positions require only preceding siblings,
// whereas auto heights require all in-flow children. Text metrics, nonzero
// collapsing margins, and unsupported layout modes stay explicitly unknown.
const flowGeometrySrc = `
var __flowFrames=new Map(),__flowHeights=new Map(),__flowGrids=new Map(),__flowBusy=new Set(),__flowVersion=-1,__flowSteps=0;
function __flowParent(node){var parent=node.parentElement;while(parent&&__geometryStyle(parent,"display")==="contents")parent=parent.parentElement;return parent;}
function __flowDisplay(node){var mode=__geometryStyle(node,"display"),parent=__flowParent(node);if(parent&&/^(flex|inline-flex|grid|inline-grid)$/.test(__geometryStyle(parent,"display"))){if(mode==="inline-flex")return "flex";if(mode==="inline-grid")return "grid";if(mode==="inline"||mode==="inline-block")return "block";}return mode;}
function __flowReset(){if(__flowVersion!==__domMutations){__flowFrames.clear();__flowHeights.clear();__flowGrids.clear();__flowBusy.clear();__flowVersion=__domMutations;__flowSteps=0;}}
function __flowGuard(key,callback,node,phase){if(++__flowSteps>10000)__geometryUnknown("layout dependency limit");if(__flowBusy.has(key))__geometryUnknown("cyclic layout dependency");__flowBusy.add(key);__flowStack.push({node:node||(key instanceof DOMElement?key:null),phase:phase||"frame"});try{return callback();}finally{__flowStack.pop();__flowBusy.delete(key);}}
function __flowLength(value,reference){var match=value.match(/^([-+]?(?:\d*\.)?\d+)(%|vw|vh|rem)$/);if(!match)return __geometryLength(value);var number=Number(match[1]);if(match[2]==="%"){if(reference===undefined)__geometryUnknown("indefinite percentage");return number*reference/100;}if(match[2]==="vw")return number*innerWidth/100;if(match[2]==="vh")return number*innerHeight/100;var font=__geometryStyle(document.documentElement,"font-size"),root=font.match(/^([-+]?(?:\d*\.)?\d+)(px|%|rem|em)$/);if(!root)__geometryUnknown("root font size");return number*Number(root[1])*(root[2]==="px"?1:root[2]==="%"?.16:16);}
function __flowClamp(node,axis,size,extra,reference){var sizing=__geometryStyle(node,"box-sizing");for(const prefix of ["max-","min-"]){var value=__geometryStyle(node,prefix+axis);if(value==="auto"||value==="none")continue;var bound=__flowLength(value,reference)+(sizing==="content-box"?extra:0);if(bound<0)__geometryUnknown("negative size constraint");size=prefix==="max-"?Math.min(size,bound):Math.max(size,bound);}return Math.max(size,extra);}
function __flowEdges(node,parentWidth){
 var edges={};for(const side of ["top","right","bottom","left"]){var border=0;if(!/^(none|hidden)$/.test(__geometryStyle(node,"border-"+side+"-style")))border=__flowLength(__geometryStyle(node,"border-"+side+"-width"));edges[side]=__flowLength(__geometryStyle(node,"padding-"+side),parentWidth)+border;}
 return edges;
}
function __flowChildren(node){var children=[],count=0;function visit(parent){if(++count>20000)__geometryUnknown("box tree limit");if(parent.childNodes.some(n=>n.nodeType===3&&n.data.trim()))__geometryUnknown("text measurement");for(const child of parent.children){var display=__geometryStyle(child,"display");if(display==="none")continue;if(display==="contents"){visit(child);continue;}if(!/^(absolute|fixed)$/.test(__geometryStyle(child,"position")))children.push(child);}}visit(node);return children;}
function __flowFrame(node){
 __flowReset();if(__flowFrames.has(node))return __flowFrames.get(node);
 return __flowGuard(node,()=>{
  var display=__flowDisplay(node),position=__geometryStyle(node,"position");
  if(!/^(block|flow-root|flex|grid)$/.test(display))__geometryUnknown("layout mode "+display+" on "+node.localName+"."+node.className.slice(0,120));
  if(!/^(static|relative|sticky)$/.test(position))__geometryUnknown("flow position "+position);
  if(__geometryStyle(node,"float")!=="none"||__geometryStyle(node,"clear")!=="none"||__geometryStyle(node,"writing-mode")!=="horizontal-tb"||__geometryStyle(node,"direction")!=="ltr")__geometryUnknown("float, clearance or writing direction");
  var root=node===document.documentElement,parent=root?null:__flowParent(node),pf=root?{x:0,y:0,contentX:0,contentY:0,contentWidth:innerWidth}:__flowFrame(parent);
  var margins={},autoMargins={};for(const side of ["top","right","bottom","left"]){var value=__geometryStyle(node,"margin-"+side);autoMargins[side]=value==="auto";margins[side]=value==="auto"?0:__flowLength(value,pf.contentWidth);if((side==="top"||side==="bottom")&&margins[side]!==0&&node.localName!=="body")__geometryUnknown("collapsing margins");}
  var edges=__flowEdges(node,pf.contentWidth),value=__geometryStyle(node,"width"),width=value==="auto"?pf.contentWidth-margins.left-margins.right:__flowLength(value,pf.contentWidth);
  var sizing=__geometryStyle(node,"box-sizing");if(value!=="auto"&&sizing==="content-box")width+=edges.left+edges.right;else if(sizing!=="content-box"&&sizing!=="border-box")__geometryUnknown("box sizing");
  if(width<0)__geometryUnknown("negative flow width");
  width=__flowClamp(node,"width",width,edges.left+edges.right,pf.contentWidth);
  var remaining=pf.contentWidth-width-margins.left-margins.right;if(remaining>0){var autos=Number(autoMargins.left)+Number(autoMargins.right);if(autoMargins.left)margins.left=remaining/autos;if(autoMargins.right)margins.right=remaining/autos;}
  var x=pf.contentX+margins.left,y=pf.contentY+margins.top,gridHeight=null;
  if(parent){var mode=__flowDisplay(parent),children=__flowChildren(parent),index=children.indexOf(node);if(index<0)__geometryUnknown("not in normal flow");
   if(mode==="flex"){
    var direction=__geometryStyle(parent,"flex-direction"),gap=__flowLength(__geometryStyle(parent,direction==="column"?"row-gap":"column-gap"),pf.contentWidth);
    if(!/^(row|column)$/.test(direction)||__geometryStyle(parent,"flex-wrap")!=="nowrap"||!/^(normal|flex-start|start)$/.test(__geometryStyle(parent,"justify-content"))||!/^(flex-start|start)$/.test(__geometryStyle(parent,"align-items")))__geometryUnknown("flex distribution");
    for(const child of children){if(__geometryStyle(child,"flex-grow")!=="0"||__geometryStyle(child,"flex-shrink")!=="0"||__geometryStyle(child,"flex-basis")!=="auto"||__geometryStyle(child,"order")!=="0")__geometryUnknown("flex sizing");for(const side of ["top","right","bottom","left"])if(__flowLength(__geometryStyle(child,"margin-"+side),pf.contentWidth)!==0)__geometryUnknown("flex margins");}
    for(const previous of children.slice(0,index)){if(direction==="row")x+=__flowFrame(previous).width+gap;else y+=__flowHeight(previous)+gap;}
    if(direction==="row"&&value==="auto")__geometryUnknown("intrinsic flex width");
   }else if(mode==="grid"){
    if(Object.values(autoMargins).some(Boolean))__geometryUnknown("grid auto margins");
    var grid=__flowGrid(parent),columns=grid.columns,rows=grid.rows,columnGap=grid.columnGap,rowGap=grid.rowGap,col=index%columns.length,row=Math.floor(index/columns.length);
    for(const property of ["grid-column","grid-row","grid-column-start","grid-column-end","grid-row-start","grid-row-end","grid-area"])if(__geometryStyle(node,property)!=="auto")__geometryUnknown("grid placement");if(row>=rows.length)__geometryUnknown("grid implicit tracks");if(!/^(auto|stretch)$/.test(__geometryStyle(node,"align-self"))||!/^(auto|stretch)$/.test(__geometryStyle(node,"justify-self")))__geometryUnknown("grid self alignment");for(const side of ["top","right","bottom","left"])if(__geometryStyle(node,"margin-"+side).includes("%"))__geometryUnknown("grid percentage margin");
    if(__geometryStyle(parent,"align-items")!=="stretch")__geometryUnknown("grid alignment");x+=columns.slice(0,col).reduce((a,b)=>a+b,0)+col*columnGap;y+=rows.slice(0,row).reduce((a,b)=>a+b,0)+row*rowGap;edges=__flowEdges(node,columns[col]);width=value==="auto"?columns[col]-margins.left-margins.right:__flowLength(value,columns[col])+(sizing==="content-box"?edges.left+edges.right:0);width=__flowClamp(node,"width",width,edges.left+edges.right,columns[col]);gridHeight=rows[row]-margins.top-margins.bottom;
   }else if(mode==="block"||mode==="flow-root"){
    for(const previous of children.slice(0,index)){var frame=__flowFrame(previous);y+=__flowHeight(previous)+frame.margins.top+frame.margins.bottom;}
   }else __geometryUnknown("parent layout "+mode);
  }
  var offsetX=0,offsetY=0;if(position==="relative"){var left=__geometryStyle(node,"left"),right=__geometryStyle(node,"right"),top=__geometryStyle(node,"top"),bottom=__geometryStyle(node,"bottom");offsetX=left!=="auto"?__flowLength(left,pf.contentWidth):right!=="auto"?-__flowLength(right,pf.contentWidth):0;offsetY=top!=="auto"?__flowLength(top):bottom!=="auto"?-__flowLength(bottom):0;}
  var frame={x:x+offsetX,y:y+offsetY,width,contentX:x+offsetX+edges.left,contentY:y+offsetY+edges.top,contentWidth:width-edges.left-edges.right,edges,margins,gridHeight};__flowFrames.set(node,frame);return frame;
 });
}
function __flowTrackTokens(value){var tracks=__cssSplit(value.trim()," ").filter(Boolean),out=[];for(const track of tracks){var repeat=track.match(/^repeat\((\d+),\s*([\s\S]+)\)$/);if(repeat){var inner=__flowTrackTokens(repeat[2]),count=Number(repeat[1]);if(!count||count*inner.length>64)__geometryUnknown("grid repeat limit");for(var i=0;i<count;i++)out.push(...inner);}else out.push(track);}if(!out.length||out.length>64)__geometryUnknown("grid tracks");return out;}
function __flowTracks(value,reference,gap=0){var tracks=__flowTrackTokens(value),fractions=0,fixed=0,values=tracks.map(track=>{var fraction=track.match(/^minmax\(0(?:px)?,\s*([\d.]+)fr\)$/);if(fraction){fractions+=Number(fraction[1]);return {fraction:Number(fraction[1])};}if(track.includes("fr")||track==="none"||track==="auto")__geometryUnknown("intrinsic grid track "+track);var size=__flowLength(track,reference);if(size<0)__geometryUnknown("negative grid track");fixed+=size;return size;});if(fractions&&reference===undefined)__geometryUnknown("indefinite fractional tracks");return values.map(value=>typeof value==="number"?value:Math.max(0,reference-fixed-gap*(tracks.length-1))*value.fraction/fractions);}
function __flowGrid(node){
 if(__flowGrids.has(node))return __flowGrids.get(node);
 return __flowGuard("grid:"+node.__styleId,()=>{
  for(const property of ["grid-auto-flow","grid-auto-rows","grid-auto-columns","justify-items","justify-content","align-content"]){var allowed=property==="grid-auto-flow"?/^row$/:property.startsWith("grid-auto-")?/^auto$/:/^(normal|stretch|start)$/;if(!allowed.test(__geometryStyle(node,property)))__geometryUnknown("grid distribution "+property);}
  var frame=__flowFrame(node),children=__flowChildren(node),columnGap=__flowLength(__geometryStyle(node,"column-gap"),frame.contentWidth),rowGap=__flowLength(__geometryStyle(node,"row-gap"),frame.contentWidth),columns=__intrinsicColumns(node,children,__geometryStyle(node,"grid-template-columns"),frame.contentWidth,columnGap),rowValue=__geometryStyle(node,"grid-template-rows"),tokens=rowValue==="none"?[]:__flowTrackTokens(rowValue),count=Math.max(tokens.length,Math.ceil(children.length/columns.length)),rows=[];
  if(__geometryStyle(node,"height")!=="auto"&&(!tokens.length||tokens.includes("auto")||count>tokens.length))__geometryUnknown("grid auto row stretching");
  if(count>4096)__geometryUnknown("grid row limit");for(var row=0;row<count;row++){var token=tokens[row]||"auto",height=0;if(token!=="auto")height=__flowTracks(token)[0];else for(var index=row*columns.length;index<Math.min(children.length,(row+1)*columns.length);index++){var child=children[index],value=__geometryStyle(child,"height"),edges=__flowEdges(child,columns[index%columns.length]),size;if(value==="auto"){if(child.childNodes.some(n=>n.nodeType===3&&n.data.trim())){var metrics=__intrinsicText(child);if(metrics.maximum>columns[index%columns.length]-edges.left-edges.right)__geometryUnknown("grid text line wrapping");size=metrics.lineHeight+edges.top+edges.bottom;}else {if(__flowChildren(child).length)__geometryUnknown("intrinsic grid child height");size=edges.top+edges.bottom;}}else size=__flowLength(value)+(__geometryStyle(child,"box-sizing")==="content-box"?edges.top+edges.bottom:0);height=Math.max(height,__flowClamp(child,"height",size,edges.top+edges.bottom));}rows.push(height);}
  var grid={columns,rows,columnGap,rowGap};__flowGrids.set(node,grid);return grid;
 },node,"grid tracks");
}
function __flowHeight(node){
 if(__flowHeights.has(node))return __flowHeights.get(node);
 return __flowGuard("height:"+(node.__styleId||(node.__styleId=++__styleNodeId)),()=>{
  var frame=__flowFrame(node),value=__geometryStyle(node,"height"),height;
  if(value!=="auto")height=__flowLength(value)+(__geometryStyle(node,"box-sizing")==="content-box"?frame.edges.top+frame.edges.bottom:0);
  else if(frame.gridHeight!==null)height=frame.gridHeight;
  else if(__geometryStyle(node,"container-type")==="size")height=frame.edges.top+frame.edges.bottom;
  else if(node.childNodes.some(n=>n.nodeType===3&&n.data.trim())){var metrics=__intrinsicText(node);if(metrics.maximum>frame.contentWidth)__geometryUnknown("text line wrapping");height=metrics.lineHeight+frame.edges.top+frame.edges.bottom;}
  else {var children=__flowChildren(node),mode=__flowDisplay(node);if(mode==="flex"&&__geometryStyle(node,"flex-direction")==="row")height=children.reduce((max,child)=>Math.max(max,__flowHeight(child)),0)+frame.edges.top+frame.edges.bottom;
   else if(mode==="grid"){var grid=__flowGrid(node);height=grid.rows.reduce((a,b)=>a+b,0)+Math.max(0,grid.rows.length-1)*grid.rowGap+frame.edges.top+frame.edges.bottom;}
   else height=children.reduce((sum,child)=>{var cf=__flowFrame(child);return sum+__flowHeight(child)+cf.margins.top+cf.margins.bottom;},0)+frame.edges.top+frame.edges.bottom+(mode==="flex"?Math.max(0,children.length-1)*__flowLength(__geometryStyle(node,"row-gap"),frame.contentWidth):0);
  }if(height<0)__geometryUnknown("negative flow height");height=__flowClamp(node,"height",height,frame.edges.top+frame.edges.bottom);__flowHeights.set(node,height);return height;
 },node,"height");
}
function __flowBox(node){var frame=__flowFrame(node),x=frame.x-__virtualScrollX,y=frame.y-__virtualScrollY;for(var parent=node.parentElement;parent;parent=parent.parentElement){x-=parent.__scrollLeft||0;y-=parent.__scrollTop||0;}for(var ancestor=node;ancestor;ancestor=ancestor.parentElement)if(__geometryStyle(ancestor,"position")==="sticky"){var sf=__flowFrame(ancestor),top=__geometryStyle(ancestor,"top");if(__virtualScrollY||__virtualScrollX||top!=="auto"&&sf.y<__flowLength(top)||__geometryStyle(ancestor,"bottom")!=="auto"||__geometryStyle(ancestor,"left")!=="auto"||__geometryStyle(ancestor,"right")!=="auto")__geometryUnknown("active sticky constraints");for(var parent=ancestor.parentElement;parent;parent=parent.parentElement)if(parent.__scrollTop||parent.__scrollLeft||__geometryStyle(parent,"overflow-y")!=="visible")__geometryUnknown("sticky scroll container");}return {rect:new DOMRect(x,y,frame.width,__flowHeight(node)),box:true};}
`
