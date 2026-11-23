package routeexec

// Actual DOM writes produce records; observer callbacks run at a microtask
// checkpoint, rather than pretending mutations happened during observation.
const mutationObserverSrc = `
var __mutationObservers=new Set(),__mutationDelivery=false;
function __queueMutation(record){
 if(typeof __mutationObservers==="undefined")return;
 for(const observer of __mutationObservers){var old=false,matched=false;
  for(const [node,options] of observer.__nodes){if(record.target!==node&&(!options.subtree||!node.contains(record.target)))continue;
   if(record.type==="attributes"&&(!options.attributes||options.attributeFilter&&!options.attributeFilter.includes(record.attributeName)))continue;
   if(record.type==="childList"&&!options.childList||record.type==="characterData"&&!options.characterData)continue;
   matched=true;old=old||(record.type==="attributes"?options.attributeOldValue:record.type==="characterData"?options.characterDataOldValue:false);
  }
  if(matched){if(observer.__records.length>=4096)throw new RangeError("mutation record limit");observer.__records.push(Object.assign({},record,{oldValue:old?record.oldValue:null}));}
 }
 if(__mutationDelivery)return;__mutationDelivery=true;Promise.resolve().then(()=>{__mutationDelivery=false;for(const observer of Array.from(__mutationObservers)){var records=observer.takeRecords();if(records.length)observer.__callback(records,observer);}});
}
class MutationObserver {
 constructor(callback){if(typeof callback!=="function")throw new TypeError("MutationObserver callback required");this.__callback=callback;this.__nodes=new Map();this.__records=[];}
 observe(node,options={}){if(!(node instanceof DOMNode))throw new TypeError("observe requires Node");options=Object.assign({},options);if(options.attributes===undefined&&(options.attributeOldValue!==undefined||options.attributeFilter!==undefined))options.attributes=true;if(options.characterData===undefined&&options.characterDataOldValue!==undefined)options.characterData=true;
  if(!options.attributes&&!options.childList&&!options.characterData||!options.attributes&&(options.attributeOldValue||options.attributeFilter)||!options.characterData&&options.characterDataOldValue)throw new TypeError("invalid mutation options");
  if(options.attributeFilter)options.attributeFilter=Array.from(options.attributeFilter,String);if(__mutationObservers.size>=256||this.__nodes.size>=4096)throw new RangeError("mutation observer limit");this.__nodes.set(node,options);__mutationObservers.add(this);
 }
 disconnect(){this.__nodes.clear();this.__records=[];__mutationObservers.delete(this);}
 takeRecords(){var records=this.__records;this.__records=[];return records;}
}
globalThis.MutationObserver=window.MutationObserver=MutationObserver;
`
