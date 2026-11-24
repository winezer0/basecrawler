package routeexec

// Intrinsic contributions are resolved without asking a child for its frame:
// that frame already depends on the tracks being sized. Unsupported text/font,
// percentage and replaced-element contributions remain pending, never zero.
const intrinsicGeometrySrc = `
function __intrinsicClamp(node,size,extra,reference){
 var sizing=__geometryStyle(node,"box-sizing");
 for(const prefix of ["max-","min-"]){var value=__geometryStyle(node,prefix+"width");if(value==="auto"||value==="none")continue;if(reference===undefined&&value.includes("%")){if(prefix==="max-")continue;value="0px";}var bound=__flowLength(value,reference)+(sizing==="content-box"?extra:0);if(bound<0)__geometryUnknown("negative intrinsic constraint");size=prefix==="max-"?Math.min(size,bound):Math.max(size,bound);}
 return Math.max(extra,size);
}
function __intrinsicWidth(node,equalContributions=false,reference,maxContent=false,ignorePreferred=false){
 return __flowGuard("intrinsic:"+(node.__styleId||(node.__styleId=++__styleNodeId)),()=>{
  var replaced=/^(img|video|canvas|svg|input|select|textarea|button)$/.test(node.localName);
  if(__geometryStyle(node,"overflow-x")!=="visible")__geometryUnknown("intrinsic scrollable minimum");
  var value=ignorePreferred?"auto":__geometryStyle(node,"width"),edges=__flowEdges(node,reference===undefined?0:reference),extra=edges.left+edges.right,width;
  // Cyclic percentages of non-replaced preferred sizes behave as auto only
  // during intrinsic contribution sizing. Final layout resolves them normally.
  if(value.includes("%")&&reference===undefined){if(replaced)__geometryUnknown("intrinsic replaced percentage");value="auto";}
  if(value!=="auto")width=__flowLength(value,reference)+(__geometryStyle(node,"box-sizing")==="content-box"?extra:0);
  else if(/^(inline-size|size)$/.test(__geometryStyle(node,"container-type"))){
   // Inline size containment removes content contributions, not padding,
   // borders, margins or explicit min/max constraints.
   if(replaced||__geometryStyle(node,"writing-mode")!=="horizontal-tb"||!/^(block|flow-root|flex|grid)$/.test(__flowDisplay(node)))__geometryUnknown("intrinsic containment layout");
   for(const property of ["contain-intrinsic-size","contain-intrinsic-width"])if(__geometryStyle(node,property)!=="none")__geometryUnknown("intrinsic containment substitute size");
   width=extra;
  }
  else {
   if(replaced)__geometryUnknown("intrinsic replaced element "+node.localName);
   var mode=__flowDisplay(node);if(!/^(block|flow-root|flex)$/.test(mode))__geometryUnknown("intrinsic layout "+mode);
   if(node.childNodes.some(n=>n.nodeType===3&&n.data.trim())){var text=__intrinsicText(node);if(equalContributions&&text.minimum!==text.maximum)__geometryUnknown("auto grid max-content growth");width=(maxContent?text.maximum:text.minimum)+extra;}
   else {var children=__flowChildren(node),flexRow=mode==="flex"&&__geometryStyle(node,"flex-direction")==="row";
    if(mode==="flex"&&(__geometryStyle(node,"flex-wrap")!=="nowrap"||! /^(row|column)$/.test(__geometryStyle(node,"flex-direction"))))__geometryUnknown("intrinsic flex direction");
    if(flexRow&&children.some(child=>__geometryStyle(child,"flex-grow")!=="0"||__geometryStyle(child,"flex-basis")!=="auto"))__geometryUnknown("intrinsic flex factors");
    width=extra;for(const child of children){var contribution=__intrinsicWidth(child,equalContributions,undefined,maxContent);if(flexRow&&__geometryStyle(child,"flex-shrink")!=="0"&&__intrinsicWidth(child,false,undefined,!maxContent)!==contribution)__geometryUnknown("intrinsic flexible content range");width=flexRow?width+contribution:Math.max(width,contribution+extra);}
    if(flexRow&&children.length>1)width+=(children.length-1)*__flowLength(__geometryStyle(node,"column-gap"),reference===undefined?0:reference);
   }
  }
  width=__intrinsicClamp(node,width,extra,reference);
  return width+["left","right"].reduce((sum,side)=>{var value=__geometryStyle(node,"margin-"+side);return sum+(value==="auto"?0:__flowLength(value,reference===undefined?0:reference));},0);
 },node,"min-content width");
}
function __intrinsicColumns(node,children,value,reference,gap){
 var tracks=value==="none"?[__geometryStyle(node,"grid-auto-columns")]:__flowTrackTokens(value);
 if(!tracks.some(t=>t==="auto"||/^([\d.]+)fr$/.test(t)))return __flowTracks(value,reference,gap);
 var minima=tracks.map(()=>0),fixed=0,fractions=0,autos=[];
 for(var index=0;index<children.length;index++){var track=index%tracks.length;if(tracks[track]==="auto"||/^([\d.]+)fr$/.test(tracks[track]))minima[track]=Math.max(minima[track],__intrinsicWidth(children[index],tracks[track]==="auto"));}
 var widths=tracks.map((track,index)=>{var fraction=track.match(/^(?:minmax\(0(?:px)?,\s*)?([\d.]+)fr\)?$/);if(fraction){fractions+=Number(fraction[1]);return {fraction:Number(fraction[1]),minimum:minima[index]};}var width;if(track==="auto"){autos.push(index);width=minima[index];}else width=__flowLength(track,reference);if(width<0)__geometryUnknown("negative grid track");fixed+=width;return width;});
 var remaining=reference-fixed-gap*(tracks.length-1),active=widths.filter(w=>typeof w!=="number"),unit=0;
 while(active.length){unit=Math.max(0,remaining)/Math.max(1,fractions);var frozen=active.filter(w=>w.minimum>w.fraction*unit);if(!frozen.length)break;for(const value of frozen){remaining-=value.minimum;fractions-=value.fraction;}active=active.filter(w=>!frozen.includes(w));}
 widths=widths.map(w=>typeof w==="number"?w:Math.max(w.minimum,w.fraction*unit));
 if(!widths.some(w=>!Number.isFinite(w))&&autos.length&&!tracks.some(t=>t.includes("fr"))&&/^(normal|stretch)$/.test(__geometryStyle(node,"justify-content"))){var free=Math.max(0,reference-gap*(tracks.length-1)-widths.reduce((a,b)=>a+b,0))/autos.length;for(const index of autos)widths[index]+=free;}
 return widths;
}
`
