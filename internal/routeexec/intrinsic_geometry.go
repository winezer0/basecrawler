package routeexec

// Intrinsic contributions are resolved without asking a child for its frame:
// that frame already depends on the tracks being sized. Unsupported text/font,
// percentage and replaced-element contributions remain pending, never zero.
const intrinsicGeometrySrc = `
function __intrinsicWidth(node,equalContributions=false){
 return __flowGuard("intrinsic:"+node.__styleId,()=>{
  for(const side of ["left","right"])if(__geometryStyle(node,"margin-"+side).includes("%"))__geometryUnknown("intrinsic percentage margins");
  if(__geometryStyle(node,"overflow-x")!=="visible")__geometryUnknown("intrinsic scrollable minimum");
  var value=__geometryStyle(node,"width"),edges=__flowEdges(node),extra=edges.left+edges.right,width;
  if(value!=="auto"){if(value.includes("%"))__geometryUnknown("intrinsic percentage width");width=__flowLength(value)+(__geometryStyle(node,"box-sizing")==="content-box"?extra:0);}
  else {
   if(/^(img|video|canvas|svg|input|select|textarea|button)$/.test(node.localName))__geometryUnknown("intrinsic replaced element "+node.localName);
   var mode=__flowDisplay(node);if(!/^(block|flow-root)$/.test(mode))__geometryUnknown("intrinsic layout "+mode);
   if(__geometryStyle(node,"min-width")!=="auto")__geometryUnknown("intrinsic explicit minimum");
   if(node.childNodes.some(n=>n.nodeType===3&&n.data.trim())){var text=__intrinsicText(node);if(equalContributions&&text.minimum!==text.maximum)__geometryUnknown("auto grid max-content growth");width=text.minimum+extra;}else {var children=__flowChildren(node);width=extra;for(const child of children)width=Math.max(width,__intrinsicWidth(child,equalContributions)+extra);}
  }
  width=__flowClamp(node,"width",width,extra);
  return width+["left","right"].reduce((sum,side)=>{var value=__geometryStyle(node,"margin-"+side);return sum+(value==="auto"?0:__flowLength(value));},0);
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
