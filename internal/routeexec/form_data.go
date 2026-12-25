package routeexec

// Read observed successful text controls only. Unsupported control semantics
// fail explicitly rather than fabricate a body. Construction never submits.
const formDataSrc = `
globalThis.FormData=class FormData {
 constructor(form){
  this.__pairs=[];this.__bytes=0;
  if(form===undefined)return;
  if(!form||form.localName!=="form")throw new TypeError("FormData requires a form");
  for(const node of form.ownerDocument.querySelectorAll("input,textarea,select,button")){
   const owner=node.getAttribute("form");
   if(owner!==null ? (!form.id||owner!==form.id) : node.closest("form")!==form)continue;
   if(node.disabled||!node.name)continue;
   if(node.closest("fieldset[disabled]"))throw new TypeError("disabled fieldset FormData semantics unsupported");
   const type=(node.type||"text").toLowerCase();
   if(node.localName==="button"||["submit","button","reset","image"].includes(type))continue;
   if(["checkbox","radio"].includes(type)&&!node.checked)continue;
   if(type==="file"||node.localName==="select"||node.hasAttribute("dirname"))throw new TypeError("FormData control semantics unsupported");
   let value=node.value;
   if(node.localName==="textarea"&&node.__value===undefined)value=node.textContent;
   if(["checkbox","radio"].includes(type)&&!node.hasAttribute("value")&&node.__value===undefined)value="on";
   this.append(node.name,value);
  }
 }
 append(name,value){if(typeof value!=="string")throw new TypeError("FormData supports string values only");if(this.__pairs.length>=256||this.__bytes+String(name).length+value.length>65536)throw new RangeError("FormData execution limit");this.__bytes+=String(name).length+value.length;this.__pairs.push([String(name),value]);}
 get(name){const pair=this.__pairs.find(p=>p[0]===String(name));return pair?pair[1]:null;}
 getAll(name){return this.__pairs.filter(p=>p[0]===String(name)).map(p=>p[1]);}
 has(name){return this.__pairs.some(p=>p[0]===String(name));}
 *entries(){for(const p of this.__pairs)yield p.slice();}
 [Symbol.iterator](){return this.entries();}
};
`
