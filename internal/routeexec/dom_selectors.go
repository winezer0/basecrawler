package routeexec

// A deliberate CSS selector subset. Unsupported syntax throws and is reported;
// returning a fabricated match would corrupt hydration and URL provenance.
const domSelectorsSrc = `
function __domSelectorError(selector){__domGap("selector:"+selector.slice(0,200));throw new SyntaxError("unsupported or invalid selector: "+selector.slice(0,200));}
function __domCompileSelector(selector){
  selector=String(selector);if(!selector.trim()||selector.length>2048||/\\[0-9a-fA-F]/.test(selector))return __domSelectorError(selector);
  var groups=[],tokens=[],buffer="",quote="",brackets=0,parens=0,escaped=false;
  function flush(){if(buffer.trim()){tokens.push(buffer.trim());buffer="";}}
  function finish(){flush();if(!tokens.length||tokens[0]===" "||tokens[0]===">"||tokens[tokens.length-1]===">")return __domSelectorError(selector);if(tokens[tokens.length-1]===" ")tokens.pop();groups.push(tokens);tokens=[];}
  for(const c of selector){
    if(escaped){buffer+=c;escaped=false;continue;}if(c==="\\"){buffer+=c;escaped=true;continue;}
    if(quote){buffer+=c;if(c===quote)quote="";continue;}if(c==='"'||c==="'"){quote=c;buffer+=c;continue;}
    if(c==="[")brackets++;if(c==="]")brackets--;if(c==="(")parens++;if(c===")")parens--;
    if(brackets<0||parens<0)return __domSelectorError(selector);
    if(!brackets&&!parens){
      if(c===","){finish();continue;}
      if(c===">"){flush();if(tokens[tokens.length-1]===" ")tokens.pop();if(!tokens.length||tokens[tokens.length-1]===">")return __domSelectorError(selector);tokens.push(">");continue;}
      if(/\s/.test(c)){flush();if(tokens.length&&tokens[tokens.length-1]!==">"&&tokens[tokens.length-1]!==" ")tokens.push(" ");continue;}
      if(c==="+"||c==="~")return __domSelectorError(selector);
    }buffer+=c;
  }
  if(escaped||quote||brackets||parens)return __domSelectorError(selector);finish();
  function unescape(text){return text.replace(/\\(.)/g,"$1");}
  function compound(text,depth){
    if(depth>8)return __domSelectorError(selector);var checks=[],match=text.match(/^(\*|[a-zA-Z_][\w-]*)/);
    if(match){var tag=match[0].toLowerCase();checks.push(n=>tag==="*"||n.localName===tag);text=text.slice(match[0].length);}
    while(text){
      if(match=text.match(/^([.#])((?:[\w-]|\\.)+)/)){var kind=match[1],value=unescape(match[2]);checks.push(((kind,value)=>n=>kind==="#"?n.id===value:n.classList.contains(value))(kind,value));}
      else if(match=text.match(/^\[\s*([\w:-]+)\s*(?:(\^=|\$=|\*=|~=|\|=|=)\s*(?:"((?:\\.|[^"\\])*)"|'((?:\\.|[^'\\])*)'|([^\s\]]+))\s*)?\]/)){
        var name=match[1],op=match[2],value=unescape(match[3]!==undefined?match[3]:match[4]!==undefined?match[4]:match[5]||"");
        checks.push(((name,op,value)=>n=>{var actual=n.getAttribute(name);if(actual===null)return false;if(!op)return true;if(op==="=")return actual===value;if(op==="~=")return !!value&&actual.split(/\s+/).includes(value);if(op==="|=")return actual===value||actual.startsWith(value+"-");if(!value)return false;return op==="^="?actual.startsWith(value):op==="$="?actual.endsWith(value):actual.includes(value);})(name,op,value));
      }
      else if(match=text.match(/^:not\(([^()]+)\)/)){var excluded=compound(match[1],depth+1);checks.push((excluded=>(n,scope)=>!excluded(n,scope))(excluded));}
      else if(match=text.match(/^:(scope|first-child|last-child)(?![\w-])/)){var pseudo=match[1];checks.push(((pseudo)=> (n,scope)=>pseudo==="scope"?n===scope:pseudo==="first-child"?n.parentNode&&n.parentNode.firstElementChild===n:n.parentNode&&n.parentNode.lastElementChild===n)(pseudo));}
      else return __domSelectorError(selector);
      text=text.slice(match[0].length);
    }
    if(!checks.length)return __domSelectorError(selector);return (n,scope)=>n&&n.nodeType===1&&checks.every(check=>check(n,scope));
  }
  var chains=groups.map(tokens=>{
    if(tokens.length%2===0)return __domSelectorError(selector);
    return tokens.map((token,i)=>i%2?token:compound(token,0));
  });
  function matches(n,chain,index,scope){
    if(!chain[index](n,scope))return false;if(index===0)return true;
    if(chain[index-1]===">")return matches(n.parentElement,chain,index-2,scope);
    for(var parent=n.parentElement;parent;parent=parent.parentElement)if(matches(parent,chain,index-2,scope))return true;return false;
  }
  return (n,scope)=>chains.some(chain=>matches(n,chain,chain.length-1,scope));
}
function __domQuery(root,selector,first){
  var match=__domCompileSelector(selector),result=[],stack=Array.from(root.childNodes).reverse();
  while(stack.length){var n=stack.pop();if(n.nodeType===1&&match(n,root.nodeType===9?root.documentElement:root)){result.push(n);if(first)return n;}for(var i=n.childNodes.length-1;i>=0;i--)stack.push(n.childNodes[i]);}
  return first?null:__domList(result);
}
`
