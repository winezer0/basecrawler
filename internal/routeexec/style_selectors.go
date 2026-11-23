package routeexec

// Style matching is separate from querySelector: unmatched structural tests can
// exclude a rule without pretending to implement its unknown pseudo-classes.
const styleSelectorsSrc = `
function __cssFail(message){__domUnsupported("computed-style:"+message);}
function __cssSplit(text,delimiter){
 var out=[],start=0,level=0,quote="";
 for(var i=0;i<text.length;i++){var c=text[i];if(c==="\\"){i++;continue;}if(quote){if(c===quote)quote="";continue;}if(c==='"'||c==="'"){quote=c;continue;}if(c==="("||c==="[")level++;if(c===")"||c==="]")level--;if(c===delimiter&&!level){out.push(text.slice(start,i).trim());start=i+1;}}
 out.push(text.slice(start).trim());return out;
}
function __cssUnescape(text){return text.replace(/\\([0-9a-fA-F]{1,6}\s?|.)/g,(_,value)=>/^[0-9a-fA-F]/.test(value)?String.fromCodePoint(parseInt(value.trim(),16)||65533):value);}
function __cssSpecCompare(a,b){for(var i=0;i<3;i++)if(a[i]!==b[i])return a[i]-b[i];return 0;}
function __cssNth(argument,name,depth){
 var of=argument.trim().match(/^(.+?)\s+of\s+([\s\S]+)$/i),selector=null;
 if(of){if(name.includes("of-type"))__cssFail("of selector on nth-of-type");selector=__cssSelector(of[2],depth+1);argument=of[1];}
 var formula=argument.replace(/\s+/g,"").toLowerCase(),a=0,b=0,match;
 if(formula==="odd"){a=2;b=1;}else if(formula==="even")a=2;else if(/^[-+]?\d+$/.test(formula))b=Number(formula);
 else if(match=formula.match(/^([-+]?\d*)n(?:([-+]\d+))?$/)){a=match[1]===""||match[1]==="+"?1:match[1]==="-"?-1:Number(match[1]);b=Number(match[2]||0);}else __cssFail("invalid nth expression "+argument);
 return {spec:selector?selector.spec:[0,0,0],match:n=>{if(!n.parentNode)return false;var siblings=n.parentNode.children.filter(item=>(!name.includes("of-type")||item.localName===n.localName&&item.namespaceURI===n.namespaceURI)&&(!selector||selector.match(item))),index=siblings.indexOf(n);if(index<0)return false;index=name.includes("last")?siblings.length-index:index+1;return a===0?index===b:(index-b)/a>=0&&Number.isInteger((index-b)/a);}};
}
function __cssSelector(text,depth){
 depth=depth||0;if(depth>24||text.length>8192)__cssFail("selector limit");
 var groups=__cssSplit(text,",").map(chain),max=[0,0,0];for(const group of groups)if(__cssSpecCompare(group.spec,max)>0)max=group.spec;
 return {spec:max,match:function(n){return groups.some(group=>group.match(n));},matchingSpec:function(n){var found=null;for(const group of groups)if(group.match(n)&&(!found||__cssSpecCompare(group.spec,found)>0))found=group.spec;return found;}};
 function chain(source){
  var tokens=[],buffer="",level=0,quote="";
  function flush(){if(buffer.trim()){tokens.push(compound(buffer.trim()));buffer="";}}
  for(var i=0;i<source.length;i++){var c=source[i];if(c==="\\"){var escape=source.slice(i).match(/^\\(?:[0-9a-fA-F]{1,6}\s?|.)/);if(!escape)__cssFail("invalid selector escape");buffer+=escape[0];i+=escape[0].length-1;continue;}if(quote){buffer+=c;if(c===quote)quote="";continue;}if(c==='"'||c==="'"){quote=c;buffer+=c;continue;}if(c==="("||c==="[")level++;if(c===")"||c==="]")level--;
   if(!level&&(/\s/.test(c)||c===">"||c==="+"||c==="~")){flush();if(/\s/.test(c)){if(tokens.length&&typeof tokens[tokens.length-1]!=="string")tokens.push(" ");}else{if(typeof tokens[tokens.length-1]==="string")tokens.pop();tokens.push(c);}continue;}buffer+=c;
  }flush();if(typeof tokens[tokens.length-1]==="string")tokens.pop();
  var spec=[0,0,0];for(const token of tokens)if(typeof token!=="string")for(var i=0;i<3;i++)spec[i]+=token.spec[i];
  function match(n,index){if(index<0)return true;if(!n||n.nodeType!==1||!tokens[index]||typeof tokens[index]==="string"||!tokens[index].match(n))return false;if(index===0)return true;var op=tokens[index-1];if(op===">")return match(n.parentElement,index-2);if(op==="+")return match(previous(n),index-2);if(op==="~"){for(var p=previous(n);p;p=previous(p))if(match(p,index-2))return true;return false;}for(var p=n.parentElement;p;p=p.parentElement)if(match(p,index-2))return true;return false;}
  return {spec:spec,match:n=>match(n,tokens.length-1)};
 }
 function previous(n){for(var p=n.previousSibling;p;p=p.previousSibling)if(p.nodeType===1)return p;return null;}
 function compound(source){
  var tests=[],deferred=[],spec=[0,0,0],rest=source,m;
  var ident=/^(?:[\w-]|\\(?:[0-9a-fA-F]{1,6}\s?|.))+/;
  if(m=rest.match(/^(\*|[a-zA-Z_][\w-]*)/)){let tag=m[0].toLowerCase();if(tag!=="*"){spec[2]++;tests.push(n=>n.localName===tag);}rest=rest.slice(m[0].length);}
  while(rest){
   if((rest[0]==="."||rest[0]==="#")&&(m=rest.slice(1).match(ident))){let kind=rest[0],value=__cssUnescape(m[0]);spec[kind==="#"?0:1]++;tests.push(n=>kind==="#"?n.id===value:n.classList.contains(value));rest=rest.slice(m[0].length+1);continue;}
   if(rest[0]==="["){
    var end=1,quote="";for(;end<rest.length;end++){var c=rest[end];if(c==="\\"){end++;continue;}if(quote){if(c===quote)quote="";continue;}if(c==='"'||c==="'"){quote=c;continue;}if(c==="]")break;}
    var raw=rest.slice(1,end),a=raw.match(/^\s*([\w:-]+)\s*(?:(\^=|\$=|\*=|~=|\|=|=)\s*(?:"((?:\\.|[^"\\])*)"|'((?:\\.|[^'\\])*)'|([^\s]+?))\s*(?:\s([is]))?)?\s*$/);
    if(!a){deferred.push(()=>__cssFail("attribute selector "+raw));}else{let name=a[1],op=a[2],value=__cssUnescape(a[3]!==undefined?a[3]:a[4]!==undefined?a[4]:a[5]||""),insensitive=a[6]==="i";tests.push(n=>{var actual=n.getAttribute(name);if(actual===null)return false;if(!op)return true;var wanted=value;if(insensitive){actual=actual.toLowerCase();wanted=wanted.toLowerCase();}if(op==="=")return actual===wanted;if(op==="~=")return !!wanted&&actual.split(/\s+/).includes(wanted);if(op==="|=")return actual===wanted||actual.startsWith(wanted+"-");return !!wanted&&(op==="^="?actual.startsWith(wanted):op==="$="?actual.endsWith(wanted):actual.includes(wanted));});}
    spec[1]++;rest=rest.slice(end+1);continue;
   }
   if(m=rest.match(/^::?([\w-]+)/)){
    let name=m[1],pseudoElement=rest.startsWith("::")||/^(before|after|first-line|first-letter)$/.test(name);rest=rest.slice(m[0].length);var argument=null;
    if(rest[0]==="("){var end=1,level=1,quote="";for(;end<rest.length;end++){var c=rest[end];if(c==="\\"){end++;continue;}if(quote){if(c===quote)quote="";continue;}if(c==='"'||c==="'"){quote=c;continue;}if(c==="(")level++;if(c===")"&&!--level)break;}argument=rest.slice(1,end);rest=rest.slice(end+1);}
    if(pseudoElement){spec[2]++;tests.push(()=>false);continue;}
    if(/^(is|where|not)$/.test(name)&&argument!==null){let inner=__cssSelector(argument,depth+1);if(name!=="where")for(var i=0;i<3;i++)spec[i]+=inner.spec[i];deferred.push(n=>name==="not"?!inner.match(n):inner.match(n));continue;}
    spec[1]++;
    if(name==="root"){tests.push(n=>n===document.documentElement);continue;}
    // Document styles have no shadow host. Shadow stylesheet scopes remain
    // unsupported rather than leaking :host rules into the light DOM.
    if(name==="host"||name==="host-context"){tests.push(()=>false);continue;}
    if(name==="first-child"||name==="last-child"){tests.push(n=>n.parentElement&&(name==="first-child"?n.parentElement.firstElementChild:n.parentElement.lastElementChild)===n);continue;}
    if(name==="empty"){tests.push(n=>!n.childNodes.some(c=>c.nodeType===1||c.nodeType===3&&c.data));continue;}
    if(name==="disabled"||name==="enabled"||name==="checked"){tests.push(n=>name==="checked"?n.checked:name==="disabled"?n.disabled:!n.disabled&&/^(button|input|select|textarea|option|optgroup|fieldset)$/.test(n.localName));continue;}
    // No pointer/focus interaction has been performed by this execution context.
    if(/^(hover|active|focus|focus-visible|focus-within|visited)$/.test(name)){tests.push(()=>false);continue;}
    if(name==="link"||name==="any-link"){tests.push(n=>/^(a|area)$/.test(n.localName)&&n.hasAttribute("href"));continue;}
    if(/^(nth-child|nth-last-child|nth-of-type|nth-last-of-type)$/.test(name)&&argument!==null){let nth=__cssNth(argument,name,depth);for(var i=0;i<3;i++)spec[i]+=nth.spec[i];tests.push(nth.match);continue;}
    if(/^(first-of-type|last-of-type|only-of-type|only-child)$/.test(name)){tests.push(n=>{if(!n.parentNode)return false;var siblings=n.parentNode.children.filter(item=>name==="only-child"||item.localName===n.localName&&item.namespaceURI===n.namespaceURI);return name.startsWith("only")?siblings.length===1:name==="first-of-type"?siblings[0]===n:siblings[siblings.length-1]===n;});continue;}
    deferred.push(()=>__cssFail("pseudo-class "+name));continue;
   }
   let unknown=rest;deferred.push(()=>__cssFail("selector "+unknown));break;
  }
  return {spec:spec,match:n=>tests.every(test=>test(n))&&deferred.every(test=>test(n))};
 }
}
`
