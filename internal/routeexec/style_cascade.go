package routeexec

const computedStyleSrc = `
var __styleSignature=null,__styleRules=[],__styleReads=0,__styleRuleIndex=new Map(),__stylePreparedVersion=-1,__styleResolved=new WeakMap();
var __styleScopes=new WeakMap(),__styleNextScope=1;
function __styleScopeID(root){if(root===document)return 0;if(!__styleScopes.has(root))__styleScopes.set(root,__styleNextScope++);return __styleScopes.get(root);}
var __styleInitial={"font-family":"serif","font-size":"16px","font-weight":"normal","font-style":"normal","line-height":"normal","white-space":"normal","font-kerning":"auto","font-variant-ligatures":"normal","letter-spacing":"normal","word-spacing":"normal","text-transform":"none","animation-name":"none","animation-duration":"0s","animation-delay":"0s","animation-fill-mode":"none","animation-direction":"normal","animation-play-state":"running","animation-timing-function":"ease","animation-iteration-count":"1",visibility:"visible","pointer-events":"auto",direction:"ltr",position:"static",opacity:"1","z-index":"auto",overflow:"visible","overflow-x":"visible","overflow-y":"visible",transform:"none","scrollbar-gutter":"auto","scroll-behavior":"auto"};
function __styleName(name){return name.startsWith("--")?name:name.replace(/[A-Z]/g,c=>"-"+c.toLowerCase());}
function __stylePrepare(){
 if(__stylePreparedVersion===__domMutations)return;
 var sheets=[],signature=[],roots=[],stack=[document];
 while(stack.length){var current=stack.pop();if(current.nodeType===9||current instanceof DOMShadowRoot)roots.push(current);if(current.__shadowRoot)stack.push(current.__shadowRoot);for(const child of current.childNodes)stack.push(child);}
 for(const root of roots)for(const node of root.querySelectorAll("style,link")){
  if(node.localName==="link"&&(!node.rel.toLowerCase().split(/\s+/).includes("stylesheet")||node.hasAttribute("disabled")))continue;
  var media=node.getAttribute("media")||"";if(media&&!matchMedia(media).matches)continue;
  var source=node.localName==="link"?node.href:"",body=node.localName==="style"?node.textContent:"";
  signature.push(__styleScopeID(root),source,body);sheets.push([body,source,root]);
 }
 signature=JSON.stringify(signature);if(signature===__styleSignature){__stylePreparedVersion=__domMutations;return;}
 __resetObservedStyles();var rules=[];
 for(const sheet of sheets)for(const rule of JSON.parse(__parseObservedStyle(sheet[0],sheet[1],__styleScopeID(sheet[2])))||[]){rule.scope=sheet[2];rules.push(rule);}
 for(var index=0;index<rules.length;index++){rules[index].compiled=null;rules[index].index=index;rules[index].matches=new WeakMap();}
 __styleRuleIndex=new Map();for(const rule of rules)for(const name of new Set(rule.declarations.map(d=>d.name))){if(!__styleRuleIndex.has(name))__styleRuleIndex.set(name,[]);__styleRuleIndex.get(name).push(rule);}
 __styleRules=rules;__styleSignature=signature;__stylePreparedVersion=__domMutations;
}
function __styleScopeGuard(node){
 for(var ancestor=node;ancestor;ancestor=__flatParent(ancestor)){
  var root=ancestor.getRootNode();
  if(root.adoptedStyleSheets&&root.adoptedStyleSheets.length||ancestor.__shadowRoot&&ancestor.__shadowRoot.adoptedStyleSheets&&ancestor.__shadowRoot.adoptedStyleSheets.length)__cssFail('adopted shadow stylesheets');
 }
}
function __styleRuleApplies(rule,node){
 if(rule.scope===node.getRootNode())return true;
 if(rule.scope instanceof DOMShadowRoot){
  if(rule.scope.host===node&&/:host(?:\b|\()/i.test(rule.selector))__cssFail('shadow host selector');
  var slot=__slotFor(node);if(slot&&slot.getRootNode()===rule.scope&&/::slotted\(/i.test(rule.selector))__cssFail('shadow slotted selector');
 }
 return false;
}
function __styleLayerCompare(a,b){a=a||[];b=b||[];for(var i=0;i<Math.max(a.length,b.length);i++){var left=i<a.length?a[i]:100000,right=i<b.length?b[i]:100000;if(left!==right)return left-right;}return 0;}
function __styleWins(a,b){
 if(!b)return true;if(a.important!==b.important)return a.important;
 if(a.inline!==b.inline)return a.inline;
 var layer=__styleLayerCompare(a.layer,b.layer);if(layer)return a.important?layer<0:layer>0;
 var spec=__cssSpecCompare(a.spec,b.spec);return spec?spec>0:a.order>=b.order;
}
function __styleShorthands(name){var out=[name];if(/^flex-(grow|shrink|basis)$/.test(name))out.push("flex");var logical=name.match(/^(margin|padding)-(top|right|bottom|left)$/);if(logical){var block=logical[2]==="top"||logical[2]==="bottom";out.push(logical[1]+(block?"-block":"-inline"),logical[1]+(block?"-block-":"-inline-")+(logical[2]==="top"||logical[2]==="left"?"start":"end"));}if(name==="container-type"||name==="container-name")out.push("container");if(name==="row-gap"||name==="column-gap")out.push("gap");if(!name.startsWith("--")&&name!=="direction"&&name!=="unicode-bidi")out.push("all");if(name.startsWith("animation-"))out.push("animation");if(/^overflow-[xy]$/.test(name))out.push("overflow");if(/^(margin|padding|inset)-(top|right|bottom|left)$/.test(name))out.push(name.slice(0,name.lastIndexOf("-")));if(/^(top|right|bottom|left)$/.test(name))out.push("inset");var border=name.match(/^border-(top|right|bottom|left)-(width|style)$/);if(border)out.push("border-"+border[2],"border-"+border[1],"border");return out;}
function __styleRelevant(declaration,name){return __styleShorthands(name).includes(declaration.name);}
function __styleResolve(node,name,trail,specified){
 if(trail.length)return __styleResolveUncached(node,name,trail,specified);
 var cache=__styleResolved.get(node);if(!cache||cache.version!==__domMutations){cache={version:__domMutations,values:new Map()};__styleResolved.set(node,cache);}var key=(specified?"specified:":"computed:")+name;if(cache.values.has(key))return cache.values.get(key);var value=__styleResolveUncached(node,name,trail,specified);cache.values.set(key,value);return value;
}
function __styleResolveUncached(node,name,trail,specified){
 __styleScopeGuard(node);
 if(name.startsWith("--")&&__registeredStyleProperty(name,__styleScopeID(node.getRootNode())))__cssFail("registered custom property "+name);
 if(++__styleReads>100000)__cssFail("read limit");if(trail.length>64)__cssFail("variable/inheritance recursion limit");
 var key=node.__styleId||(node.__styleId=++__styleNodeId),token=key+":"+name;if(trail.includes(token))return null;trail=trail.concat(token);
 var winner=null,order=0;
 function consider(declaration,rule,spec,inline){
  if(!__styleRelevant(declaration,name))return;
  var candidate={value:declaration.value,declaration:declaration.name,important:declaration.important,layer:rule.layer,spec:spec,inline:inline,order:order++};
  if(__styleWins(candidate,winner))winner=candidate;
 }
 var selected=new Set();for(const property of __styleShorthands(name))for(const rule of __styleRuleIndex.get(property)||[])selected.add(rule);
 for(const rule of Array.from(selected).sort((a,b)=>a.index-b.index)){
  if(!__styleRuleApplies(rule,node))continue;
  if(!rule.declarations.some(d=>__styleRelevant(d,name)))continue;
  var conditions=(rule.media||[]).map(query=>__styleMediaCondition(query));if(conditions.some(condition=>condition.known&&!condition.matches))continue;
  if(!rule.compiled)rule.compiled=__cssSelector(rule.selector);
  var cached=rule.matches.get(node),specificity;if(cached&&cached.version===__domMutations)specificity=cached.specificity;else{specificity=rule.compiled.matchingSpec(node);rule.matches.set(node,{version:__domMutations,specificity});}if(!specificity)continue;
  for(const condition of conditions)if(!condition.known)__cssFail(condition.error);
  for(const condition of rule.unsupported||[]){if(condition.startsWith("@container ")){__cssFail("container query layout unsupported");}else __cssFail("condition "+condition);}
  for(const declaration of rule.declarations)consider(declaration,rule,specificity,false);
 }
 for(const declaration of JSON.parse(__parseInlineStyle(node.getAttribute("style")||""))||[])consider(declaration,{},[0,0,0],true);
 var value=winner?winner.value:null;
 if(value!==null)value=__styleVariables(value,node,trail);
 if(value!==null&&!name.startsWith("--")&&/^(initial|inherit|unset|revert|revert-layer)$/i.test(value))value=value.toLowerCase();
 var inherited=name.startsWith("--")||name==="visibility"||name==="pointer-events"||name==="direction"||/^(font-|line-height$|white-space$|letter-spacing$|word-spacing$|text-transform$)/.test(name);
 if(value===null||value==="unset"||value==="inherit"){
  var parent=__flatParent(node);if(parent&&parent.nodeType!==1)parent=null;
  if((inherited||value==="inherit")&&parent)return __styleResolve(parent,name,trail,specified);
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
 if(winner&&winner.declaration==="gap"){var parts=value.trim().split(/\s+/);value=parts[name==="column-gap"&&parts.length>1?1:0];}
 if(winner&&winner.declaration==="container"){var parts=value.split("/");value=name==="container-name"?parts[0].trim():parts.length>1?parts[1].trim():"normal";}
 if(winner&&/^(margin|padding)-(block|inline)(-(start|end))?$/.test(winner.declaration)){if(__styleResolve(node,"direction",[],true)!=="ltr"||__styleResolve(node,"writing-mode",[],true)!=="horizontal-tb")__cssFail("logical box direction");if(!/-(start|end)$/.test(winner.declaration)){var parts=__cssSplit(value," ").filter(Boolean);value=parts[name.endsWith("right")||name.endsWith("bottom")?Math.min(1,parts.length-1):0];}}
 if(winner&&winner.declaration==="flex"&&name!=="flex")value=__styleFlex(value,name);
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
function __styleFlex(value,name){var fields;if(value==="none")fields=["0","0","auto"];else if(value==="auto")fields=["1","1","auto"];else{var tokens=__cssSplit(value," ").filter(Boolean),numbers=[];while(tokens.length&&/^(?:\d*\.)?\d+$/.test(tokens[0]))numbers.push(tokens.shift());if(numbers.length>2||tokens.length>1)__cssFail("flex shorthand");fields=[numbers[0]||"1",numbers[1]||"1",tokens[0]||"0%"];}return fields[name==="flex-grow"?0:name==="flex-shrink"?1:2];}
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
 __styleScopeGuard(node);
 if(pseudo)__cssFail("pseudo-element computed style "+pseudo);
 function read(name){__stylePrepare();return __styleResolve(node,__styleName(String(name)),[])||"";}
 return new Proxy({getPropertyValue:read,getPropertyPriority:()=>"",item:()=>"",cssText:""},{get:function(target,key){if(key in target)return target[key];if(typeof key!=="string")return undefined;if(key==="then")return undefined;return read(key);},set:function(){throw new TypeError("computed style is read-only");}});
};
`
