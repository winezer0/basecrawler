package routeexec

const domNamespaceSrc = `
(function(){
const P=DOMElement.prototype,oldGet=P.getAttribute,oldNames=P.getAttributeNames,oldRemove=P.removeAttribute,oldSet=P.setAttribute;
function ns(value){return value==null||value===""?null:String(value);}
function find(el,space,local){return (el.__namespaceAttributes||[]).find(a=>a.namespaceURI===space&&a.localName===local);}
P.setAttributeNS=function(space,name,value){space=ns(space);name=String(name);var parts=name.split(":");if(!/^[A-Za-z_][A-Za-z0-9_.-]*(?::[A-Za-z_][A-Za-z0-9_.-]*)?$/.test(name)){var e=new Error("invalid qualified attribute name");e.name="InvalidCharacterError";throw e;}var prefix=parts.length===2?parts[0]:null,local=parts[parts.length-1];if(prefix&&!space||prefix==="xml"&&space!=="http://www.w3.org/XML/1998/namespace"||(name==="xmlns"||prefix==="xmlns")&&space!=="http://www.w3.org/2000/xmlns/"||space==="http://www.w3.org/2000/xmlns/"&&name!=="xmlns"&&prefix!=="xmlns"){var e=new Error("invalid namespace binding");e.name="NamespaceError";throw e;}
if(space===null&&Object.prototype.hasOwnProperty.call(this.__attrs,name)){delete this.__attrs[name];}
var a=find(this,space,local),old=a?a.value:null;__domMutation();if(!a){a={namespaceURI:space,localName:local,ownerElement:this};(this.__namespaceAttributes||(this.__namespaceAttributes=[])).push(a);}a.name=name;a.nodeName=name;a.prefix=prefix;a.value=String(value);a.nodeValue=a.value;a.nodeType=2;
if(typeof __queueMutation==="function")__queueMutation({type:"attributes",target:this,attributeName:local,attributeNamespace:space,oldValue:old,addedNodes:__domList([]),removedNodes:__domList([]),previousSibling:null,nextSibling:null});};
P.getAttributeNS=function(space,local){space=ns(space);if(space===null&&Object.prototype.hasOwnProperty.call(this.__attrs,String(local)))return this.__attrs[String(local)];var a=find(this,space,String(local));return a?a.value:null;};
P.hasAttributeNS=function(space,local){return this.getAttributeNS(space,local)!==null;};
P.removeAttributeNS=function(space,local){space=ns(space);if(space===null&&Object.prototype.hasOwnProperty.call(this.__attrs,String(local))){oldRemove.call(this,String(local));return;}var a=find(this,space,String(local));if(!a)return;__domMutation();this.__namespaceAttributes.splice(this.__namespaceAttributes.indexOf(a),1);a.ownerElement=null;if(typeof __queueMutation==="function")__queueMutation({type:"attributes",target:this,attributeName:a.localName,attributeNamespace:space,oldValue:a.value,addedNodes:__domList([]),removedNodes:__domList([]),previousSibling:null,nextSibling:null});};
P.getAttribute=function(name){var value=oldGet.call(this,name);if(value!==null)return value;var a=(this.__namespaceAttributes||[]).find(a=>a.name===this.__attributeName(name));return a?a.value:null;};
P.setAttribute=function(name,value){var normalized=this.__attributeName(name);if(find(this,null,normalized)){this.setAttributeNS(null,normalized,value);return;}oldSet.call(this,name,value);};
P.removeAttribute=function(name){if(oldGet.call(this,name)!==null){oldRemove.call(this,name);return;}var a=(this.__namespaceAttributes||[]).find(a=>a.name===this.__attributeName(name));if(a)this.removeAttributeNS(a.namespaceURI,a.localName);};
P.hasAttribute=function(name){return this.getAttribute(name)!==null;};
P.getAttributeNames=function(){return oldNames.call(this).concat((this.__namespaceAttributes||[]).map(a=>a.name));};
})();
`
