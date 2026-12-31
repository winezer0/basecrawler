package routeexec

// Read observed successful text controls only. Unsupported control semantics
// fail explicitly rather than fabricate a body. Construction never submits.
const formDataSrc = `
function __formOwner(node){
 const id=node.getAttribute("form");
 if(id===null)return node.closest("form");
 const owner=id?node.ownerDocument.getElementById(id):null;
 return owner&&owner.localName==="form"?owner:null;
}
function __formControlDisabled(node){
 if(node.disabled)return true;
 for(let ancestor=node.parentElement;ancestor;ancestor=ancestor.parentElement){
  if(ancestor.localName!=="fieldset"||!ancestor.hasAttribute("disabled"))continue;
  const legend=ancestor.children.find(child=>child.localName==="legend");
  if(!legend||!legend.contains(node))return true;
 }
 return false;
}
function __isFormSubmitter(node){
 if(!node||typeof node.getAttribute!=="function")return false;
 const type=String(node.getAttribute("type")||"").toLowerCase();
 return node.localName==="button"?type!=="button"&&type!=="reset":node.localName==="input"&&(type==="submit"||type==="image");
}
globalThis.FormData=class FormData {
 constructor(form,submitter){
  this.__pairs=[];this.__bytes=0;
  if(form===undefined)return;
  if(!form||form.localName!=="form")throw new TypeError("FormData requires a form");
  if(submitter!=null){
   if(!__isFormSubmitter(submitter))throw new TypeError("FormData requires a submit button");
   if(__formOwner(submitter)!==form){const error=new Error("FormData submitter belongs to another form");error.name="NotFoundError";throw error;}
   if(submitter.localName==="input"&&String(submitter.type).toLowerCase()==="image")throw new TypeError("FormData image coordinates unsupported");
  }
  for(const node of form.ownerDocument.querySelectorAll("input,textarea,select,button")){
   if(__formOwner(node)!==form||__formControlDisabled(node)||!node.name)continue;
   const type=(node.type||"text").toLowerCase();
   if(node.localName==="button"||["submit","button","reset","image"].includes(type)){
    if(node===submitter)this.append(node.name,node.value);
    continue;
   }
   if(["checkbox","radio"].includes(type)&&!node.checked)continue;
   if(type==="file"||node.hasAttribute("dirname"))throw new TypeError("FormData control semantics unsupported");
   if(node.localName==="select"){
    for(const option of node.options)if(option.selected&&!__optionDisabled(option))this.append(node.name,option.value);
    continue;
   }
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
