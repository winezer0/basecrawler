package routeexec

// Select state is shared by DOM properties and FormData. Only existing options
// participate; changing a property never enumerates or guesses request values.
const domSelectSrc = `
function __optionOwner(option){
 for(var parent=option.parentElement;parent;parent=parent.parentElement)if(parent instanceof DOMSelectElement)return parent;
 return null;
}
function __optionDisabled(option){
 if(option.disabled)return true;
 for(var parent=option.parentElement;parent;parent=parent.parentElement){
  if(parent instanceof DOMSelectElement)break;
  if(parent.localName==="optgroup"&&parent.disabled)return true;
 }
 return false;
}
function __selectTreeChanged(node,added){
 var select=node instanceof DOMSelectElement?node:__optionOwner(node);
 if(!select)return;
 var preferred=null;
 if(added){
  var candidates=added instanceof DOMOptionElement?[added]:added.querySelectorAll?added.querySelectorAll("option"):[];
  for(var option of candidates)if(__optionOwner(option)===select&&(option.__selected===undefined?option.hasAttribute("selected"):option.__selected))preferred=option;
 }
 select.__resetSelection(preferred);
}
function __selectAttributeChanged(node,name){
 if(node instanceof DOMSelectElement&&(name==="multiple"||name==="size"))node.__resetSelection();
 if(node instanceof DOMOptionElement&&name==="selected"){
  if(!node.__selectedDirty)node.__selected=node.hasAttribute("selected");
  var owner=__optionOwner(node);if(owner)owner.__resetSelection(node.__selected?node:null);
 }
}
function __optionCollection(select,selectedOnly){
 var current=()=>select.__options().filter(option=>!selectedOnly||option.selected);
 return new Proxy({}, {get:function(_,key){
  if(key==="length")return current().length;
  if(!selectedOnly&&key==="add")return (option,before)=>select.add(option,before);
  if(!selectedOnly&&key==="remove")return index=>select.remove(index===undefined?0:index);
  if(key===Symbol.iterator)return function*(){for(var option of current())yield option;};
  if(key==="item")return index=>current()[Number(index)]||null;
  if(key==="namedItem")return name=>current().find(option=>option.id===String(name)||option.name===String(name))||null;
  if(typeof key==="string"&&/^\d+$/.test(key))return current()[Number(key)];
  return undefined;
 },set:function(){throw new TypeError("options collection mutation unsupported");}});
}
class DOMOptionElement extends DOMHTMLElement {
 constructor(owner,name="option"){super(name,owner);}
 get value(){var value=this.getAttribute("value");return value===null?this.text:value;}
 set value(value){this.setAttribute("value",value);}
 get text(){return this.textContent.replace(/[\t\n\f\r ]+/g," ").replace(/^ | $/g,"");}
 set text(value){this.textContent=value;}
 get defaultSelected(){return this.hasAttribute("selected");}
 set defaultSelected(value){if(value)this.setAttribute("selected","");else this.removeAttribute("selected");}
 get selected(){return this.__selected===undefined?this.hasAttribute("selected"):this.__selected;}
 set selected(value){
  __domMutation();this.__selected=!!value;this.__selectedDirty=true;
  var owner=__optionOwner(this);if(owner)owner.__resetSelection(this.__selected?this:null);
 }
 get index(){var owner=__optionOwner(this);return owner?owner.__options().indexOf(this):0;}
}
class DOMSelectElement extends DOMHTMLElement {
 constructor(owner,name="select"){super(name,owner);}
 __options(){return this.querySelectorAll("option").filter(option=>__optionOwner(option)===this);}
 __resetSelection(preferred){
  var options=this.__options();
  for(var option of options)if(option.__selected===undefined)option.__selected=option.hasAttribute("selected");
  if(this.multiple)return;
  var chosen=preferred&&options.includes(preferred)?preferred:null;
  if(!chosen)for(var option of options)if(option.__selected)chosen=option;
  if(!chosen&&this.size<=1)chosen=options.find(option=>!__optionDisabled(option))||null;
  for(var option of options)option.__selected=option===chosen;
 }
 get options(){return this.__optionsView||(this.__optionsView=__optionCollection(this,false));}
 get selectedOptions(){return this.__selectedView||(this.__selectedView=__optionCollection(this,true));}
 get length(){return this.__options().length;}
 get multiple(){return this.hasAttribute("multiple");}
 set multiple(value){if(value)this.setAttribute("multiple","");else this.removeAttribute("multiple");}
 get size(){var value=Number(this.getAttribute("size"));return Number.isInteger(value)&&value>=0?value:0;}
 set size(value){value=Number(value);if(!Number.isInteger(value)||value<0)throw new RangeError("invalid select size");this.setAttribute("size",value);}
 get type(){return this.multiple?"select-multiple":"select-one";}
 get value(){var option=this.__options().find(option=>option.selected);return option?option.value:"";}
 set value(value){
  __domMutation();value=String(value);var matched=false;
  for(var option of this.__options()){
   option.__selected=!matched&&option.value===value;
   if(option.__selected){matched=true;option.__selectedDirty=true;}
  }
 }
 get selectedIndex(){return this.__options().findIndex(option=>option.selected);}
 set selectedIndex(value){
  __domMutation();value=Number(value);value=Number.isFinite(value)?Math.trunc(value):-1;
  this.__options().forEach((option,index)=>{option.__selected=index===value;if(option.__selected)option.__selectedDirty=true;});
 }
 add(option,before){
  if(!(option instanceof DOMOptionElement)&&!(option instanceof DOMHTMLElement&&option.localName==="optgroup"))throw new TypeError("select.add requires option or optgroup");
  var reference=null;
  if(before instanceof DOMElement){
   if(!this.contains(before)){var error=new Error("NotFoundError");error.name="NotFoundError";throw error;}
   reference=before;
  }else if(before!=null){var index=Number(before);if(Number.isFinite(index))reference=this.__options()[Math.trunc(index)]||null;}
  (reference?reference.parentNode:this).insertBefore(option,reference);
 }
 remove(index){if(!arguments.length)return super.remove();var option=this.__options()[Number(index)];if(option)option.remove();}
}
`
