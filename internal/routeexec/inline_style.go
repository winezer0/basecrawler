package routeexec

const inlineStyleSrc = `
function __createInlineStyle(element){
 function nameOf(name){return String(name).startsWith("--")?String(name):String(name).replace(/[A-Z]/g,c=>"-"+c.toLowerCase());}
 function declarations(){return JSON.parse(__parseInlineStyle(element.getAttribute("style")||""))||[];}
 function selected(name){name=nameOf(name);var result=null;for(const d of declarations())if(d.name===name&&(!result||d.important||!result.important))result=d;return result;}
 var methods={
  getPropertyValue:function(name){var d=selected(name);return d?d.value:"";},
  getPropertyPriority:function(name){var d=selected(name);return d&&d.important?"important":"";},
  setProperty:function(name,value,priority){name=nameOf(name);priority=priority===undefined?"":String(priority).toLowerCase();if(priority&&priority!=="important")return;if(value===null||value===""){methods.removeProperty(name);return;}var values=declarations().filter(d=>d.name!==name);values.push({name:name,value:String(value),important:priority==="important"});element.setAttribute("style",values.map(d=>d.name+": "+d.value+(d.important?" !important":"")+";").join(" "));},
  removeProperty:function(name){name=nameOf(name);var old=methods.getPropertyValue(name),values=declarations().filter(d=>d.name!==name);element.setAttribute("style",values.map(d=>d.name+": "+d.value+(d.important?" !important":"")+";").join(" "));return old;},
  item:function(index){var values=declarations();return values[index]?values[index].name:"";}
 };
 return new Proxy(methods,{get:function(target,key){if(key in target)return target[key];if(key===Symbol.iterator)return function*(){for(const d of declarations())yield d.name;};if(typeof key!=="string")return undefined;if(key==="cssText")return element.getAttribute("style")||"";if(key==="length")return declarations().length;if(/^\d+$/.test(key))return methods.item(Number(key));return methods.getPropertyValue(key);},set:function(target,key,value){if(key==="cssText")element.setAttribute("style",String(value));else methods.setProperty(key,value);return true;}});
}
`
