package routeexec

const computedStyleSrc = `
var __styleSignature=null,__styleRules=[],__styleReads=0,__styleRuleIndex=new Map();
var __styleInitial={"animation-name":"none","animation-duration":"0s","animation-delay":"0s","animation-fill-mode":"none","animation-direction":"normal","animation-play-state":"running","animation-timing-function":"ease","animation-iteration-count":"1",visibility:"visible",direction:"ltr",position:"static",opacity:"1","z-index":"auto",overflow:"visible","overflow-x":"visible","overflow-y":"visible",transform:"none","scrollbar-gutter":"auto","scroll-behavior":"auto"};
function __styleName(name){return name.startsWith("--")?name:name.replace(/[A-Z]/g,c=>"-"+c.toLowerCase());}
function __stylePrepare(){
 var sheets=[],signature=[];
 for(const node of document.querySelectorAll("style,link")){
  if(node.localName==="link"&&(!node.rel.toLowerCase().split(/\s+/).includes("stylesheet")||node.hasAttribute("disabled")))continue;
  var media=node.getAttribute("media")||"";if(media&&!matchMedia(media).matches)continue;
  var source=node.localName==="link"?node.href:"",body=node.localName==="style"?node.textContent:"";
  signature.push(source,body);sheets.push([body,source]);
 }
 signature=JSON.stringify(signature);if(signature===__styleSignature)return;
 __resetObservedStyles();var rules=[];
 for(const sheet of sheets)for(const rule of JSON.parse(__parseObservedStyle(sheet[0],sheet[1]))||[])rules.push(rule);
 for(const rule of rules)rule.compiled=null;
 __styleRuleIndex=new Map();for(const rule of rules)for(const name of new Set(rule.declarations.map(d=>d.name))){if(!__styleRuleIndex.has(name))__styleRuleIndex.set(name,[]);__styleRuleIndex.get(name).push(rule);}
 __styleRules=rules;__styleSignature=signature;
}
function __styleLayerCompare(a,b){a=a||[];b=b||[];for(var i=0;i<Math.max(a.length,b.length);i++){var left=i<a.length?a[i]:100000,right=i<b.length?b[i]:100000;if(left!==right)return left-right;}return 0;}
function __styleWins(a,b){
 if(!b)return true;if(a.important!==b.important)return a.important;
 if(a.inline!==b.inline)return a.inline;
 var layer=__styleLayerCompare(a.layer,b.layer);if(layer)return a.important?layer<0:layer>0;
 var spec=__cssSpecCompare(a.spec,b.spec);return spec?spec>0:a.order>=b.order;
}
function __styleShorthands(name){var out=[name];if(!name.startsWith("--")&&name!=="direction"&&name!=="unicode-bidi")out.push("all");if(name.startsWith("animation-"))out.push("animation");if(/^overflow-[xy]$/.test(name))out.push("overflow");if(/^(margin|padding|inset)-(top|right|bottom|left)$/.test(name))out.push(name.slice(0,name.lastIndexOf("-")));if(/^(top|right|bottom|left)$/.test(name))out.push("inset");var border=name.match(/^border-(top|right|bottom|left)-(width|style)$/);if(border)out.push("border-"+border[2],"border-"+border[1],"border");return out;}
function __styleRelevant(declaration,name){return __styleShorthands(name).includes(declaration.name);}
function __styleResolve(node,name,trail,specified){
 if(name.startsWith("--")&&__registeredStyleProperty(name))__cssFail("registered custom property "+name);
 if(++__styleReads>100000)__cssFail("read limit");if(trail.length>64)__cssFail("variable/inheritance recursion limit");
 var key=node.__styleId||(node.__styleId=++__styleNodeId),token=key+":"+name;if(trail.includes(token))return null;trail=trail.concat(token);
 var winner=null,order=0;
 function consider(declaration,rule,spec,inline){
  if(!__styleRelevant(declaration,name))return;
  var candidate={value:declaration.value,declaration:declaration.name,important:declaration.important,layer:rule.layer,spec:spec,inline:inline,order:order++};
  if(__styleWins(candidate,winner))winner=candidate;
 }
 var selected=new Set();for(const property of __styleShorthands(name))for(const rule of __styleRuleIndex.get(property)||[])selected.add(rule);
 for(const rule of __styleRules.filter(rule=>selected.has(rule))){
  if(!rule.declarations.some(d=>__styleRelevant(d,name)))continue;
  var conditions=(rule.media||[]).map(query=>__styleMediaCondition(query));if(conditions.some(condition=>condition.known&&!condition.matches))continue;
  if(!rule.compiled)rule.compiled=__cssSelector(rule.selector);
  var specificity=rule.compiled.matchingSpec(node);if(!specificity)continue;
  for(const condition of conditions)if(!condition.known)__cssFail(condition.error);
  if((rule.unsupported||[]).length)__cssFail("condition "+rule.unsupported.join(" / "));
  for(const declaration of rule.declarations)consider(declaration,rule,specificity,false);
 }
 for(const declaration of JSON.parse(__parseInlineStyle(node.getAttribute("style")||""))||[])consider(declaration,{},[0,0,0],true);
 var value=winner?winner.value:null;
 if(value!==null)value=__styleVariables(value,node,trail);
 if(value!==null&&!name.startsWith("--")&&/^(initial|inherit|unset|revert|revert-layer)$/i.test(value))value=value.toLowerCase();
 var inherited=name.startsWith("--")||name==="visibility"||name==="direction";
 if(value===null||value==="unset"||value==="inherit"){
  if((inherited||value==="inherit")&&node.parentElement)return __styleResolve(node.parentElement,name,trail,specified);
  value=null;
 }
 if(value==="revert"||value==="revert-layer")__cssFail("cascade rollback "+name);
 if(value===null||value==="initial")return specified?__virtualInitialStyle(node,name):__styleDefault(node,name);
 if(winner&&winner.declaration==="animation"&&name.startsWith("animation-"))return __styleAnimation(value,name);
 if(winner&&winner.declaration==="overflow"&&name!=="overflow") {var parts=value.trim().split(/\s+/);return parts[name==="overflow-y"&&parts.length>1?1:0];}
 if(winner&&/^(margin|padding|inset|border-width|border-style)$/.test(winner.declaration)){
  var sides=["top","right","bottom","left"],side=sides.findIndex(s=>name===s||name.includes("-"+s));var parts=value.trim().split(/\s+/);if(parts.length>4)__cssFail("box shorthand "+value);value=parts[side===0?0:side===1?Math.min(1,parts.length-1):side===2?Math.min(2,parts.length-1):parts.length===4?3:Math.min(1,parts.length-1)];
 }
 if(winner&&/^(border|border-(top|right|bottom|left))$/.test(winner.declaration)){
  var parts=value.trim().split(/\s+/),width=parts.find(p=>/^(0|[\d.]+px|thin|medium|thick)$/.test(p)),borderStyle=parts.find(p=>/^(none|hidden|solid|dashed|dotted|double|groove|ridge|inset|outset)$/.test(p));value=name.endsWith("-style")?borderStyle||"none":width||"medium";
 }
 if(specified)return value;
 if(/^(display|visibility|direction|position)$/.test(name)){
  value=value.toLowerCase();var valid=name==="display"?/^(none|contents|block|inline|inline-block|flex|inline-flex|grid|inline-grid|flow-root|list-item|table|inline-table|table-row|table-cell|table-row-group|table-header-group|table-footer-group|table-column|table-column-group|table-caption)$/:name==="visibility"?/^(visible|hidden|collapse)$/:name==="direction"?/^(ltr|rtl)$/:/^(static|relative|absolute|fixed|sticky)$/;
  if(!valid.test(value))__cssFail("unresolved value "+name+":"+value);
 }
 if(name==="transform"&&value!=="none")__cssFail("transform matrix calculation");
 if(/^(width|height|top|left|right|bottom)$/.test(name))__cssFail("layout resolution "+name);
 // Layout-dependent resolved values must not be fabricated from declarations.
 if(/^(width|height|top|left|right|bottom|margin-|padding-|border-.*-width|scroll-margin-|scroll-padding-)/.test(name)&&!/^(-?[\d.]+px|0|auto|none)$/.test(value))__cssFail("unresolved length "+name+":"+value);
 return value;
}
var __styleNodeId=0;
function __styleVariables(value,node,trail){
 function find(){var quote="";for(var i=0;i<value.length;i++){var c=value[i];if(c==="\\"){i++;continue;}if(quote){if(c===quote)quote="";continue;}if(c==='"'||c==="'"){quote=c;continue;}if(value.slice(i,i+4).toLowerCase()==="var("&&(i===0||!/[\w-]/.test(value[i-1])))return i;}return -1;}
 for(var count=0,start=find();start>=0;start=find(),count++){
  if(count>=32)__cssFail("variable expansion limit");var level=1,end=start+4,quote="";
  for(;end<value.length;end++){var c=value[end];if(c==="\\"){end++;continue;}if(quote){if(c===quote)quote="";continue;}if(c==='"'||c==="'"){quote=c;continue;}if(c==="(")level++;if(c===")"&&!--level)break;}
  if(level)__cssFail("invalid variable expression");var parts=__cssSplit(value.slice(start+4,end),","),name=parts.shift().trim();
  if(!name.startsWith("--"))__cssFail("invalid variable name");var resolved=__styleResolve(node,name,trail);
  if(resolved===null){if(!parts.length)return null;resolved=__styleVariables(parts.join(","),node,trail);if(resolved===null)return null;}
  value=value.slice(0,start)+resolved+value.slice(end+1);if(value.length>65536)__cssFail("expanded CSS value limit");
 }
 return value;
}
function __styleDefault(node,name){
 if(name.startsWith("--"))return null;
 if(name==="display"){
  if(node.hasAttribute("hidden")||/^(head|script|style|link|meta|title|template)$/.test(node.localName))return "none";
  if(/^(html|body|div|p|section|article|header|footer|main|nav|aside|form|fieldset|blockquote|pre|ul|ol|h[1-6])$/.test(node.localName))return "block";
  if(node.localName==="li")return "list-item";if(/^(button|input|select|textarea)$/.test(node.localName))return "inline-block";
  if(node.localName==="table")return "table";if(node.localName==="tr")return "table-row";if(/^(td|th)$/.test(node.localName))return "table-cell";return "inline";
 }
 if(Object.prototype.hasOwnProperty.call(__styleInitial,name))return __styleInitial[name];
 if(/^scroll-padding-(top|right|bottom|left)$/.test(name))return "auto";
 if(/^(padding|scroll-margin)-(top|right|bottom|left)$/.test(name)){
  if(name.startsWith("padding-")&&/^(button|input|select|textarea|fieldset)$/.test(node.localName))__cssFail("user-agent padding "+node.localName);
  return "0px";
 }
 __cssFail("property "+name);
}
function __styleAnimation(value,name){
 return __cssSplit(value,",").map(part=>{
  var tokens=[],buffer="",level=0,quote="";
  for(const c of part){if(quote){buffer+=c;if(c===quote)quote="";continue;}if(c==='"'||c==="'"){quote=c;buffer+=c;continue;}if(c==="(")level++;if(c===")")level--;if(/\s/.test(c)&&!level){if(buffer){tokens.push(buffer);buffer="";}}else buffer+=c;}if(buffer)tokens.push(buffer);
  var fields={"animation-name":"none","animation-duration":"0s","animation-delay":"0s","animation-fill-mode":"none","animation-direction":"normal","animation-play-state":"running","animation-timing-function":"ease","animation-iteration-count":"1"},times=0,named=false;
  for(const token of tokens){
   if(/^[-+]?(?:\d*\.)?\d+(?:ms|s)$/.test(token)){if(times>=2)__cssFail("animation time values");fields[times++?"animation-delay":"animation-duration"]=token;continue;}
   if(/^(linear|ease|ease-in|ease-out|ease-in-out|step-start|step-end)$/.test(token)||/^(cubic-bezier|steps|linear)\(/.test(token)){fields["animation-timing-function"]=token;continue;}
   if(/^(infinite|\d+(?:\.\d+)?)$/.test(token)){fields["animation-iteration-count"]=token;continue;}
   if(/^(reverse|alternate|alternate-reverse|normal)$/.test(token)){fields["animation-direction"]=token;continue;}
   if(/^(forwards|backwards|both|none)$/.test(token)){fields["animation-fill-mode"]=token;continue;}
   if(/^(paused|running)$/.test(token)){fields["animation-play-state"]=token;continue;}
   if(named)__cssFail("animation shorthand "+part);fields["animation-name"]=__cssUnescape(token.replace(/^['"]|['"]$/g,""));named=true;
  }
  return fields[name];
 }).join(", ");
}
globalThis.getComputedStyle=window.getComputedStyle=function(node,pseudo){
 if(!(node instanceof DOMElement))throw new TypeError("getComputedStyle requires an Element");
 if(node.getRootNode() instanceof DOMShadowRoot)__cssFail("shadow style scope");
 if(pseudo)__cssFail("pseudo-element computed style "+pseudo);
 function read(name){__stylePrepare();return __styleResolve(node,__styleName(String(name)),[])||"";}
 return new Proxy({getPropertyValue:read,getPropertyPriority:()=>"",item:()=>"",cssText:""},{get:function(target,key){if(key in target)return target[key];if(typeof key!=="string")return undefined;if(key==="then")return undefined;return read(key);},set:function(){throw new TypeError("computed style is read-only");}});
};
`
