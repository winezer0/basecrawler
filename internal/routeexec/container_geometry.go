package routeexec

// Size queries use the nearest eligible ancestor's content box. They are never
// interpreted as viewport media queries, and absence of a container is false.
const containerGeometrySrc = `
function __styleContainerCondition(node,condition){
 var query=condition.slice("@container".length).trim(),parsed=query.match(/^(?:([a-zA-Z_][\w-]*)\s+)?\(([\s\S]+)\)$/);if(!parsed)__cssFail("container query "+query);
 var name=parsed[1]||"",features=parsed[2].split(/\)\s+and\s+\(/),tests=[];
 for(const feature of features){var match=feature.trim().match(/^(?:(min|max)-)?(width|height)\s*:\s*([-+]?(?:\d*\.)?\d+(?:px|rem|vw|vh))$/);if(match)tests.push({axis:match[2],operator:match[1]==="min"?">=":match[1]==="max"?"<=":"=",value:match[3]});else{match=feature.trim().match(/^(width|height)\s*(>=|<=|>|<|=)\s*([-+]?(?:\d*\.)?\d+(?:px|rem|vw|vh))$/);if(!match)__cssFail("container feature "+feature);tests.push({axis:match[1],operator:match[2],value:match[3]});}}
 var needsHeight=tests.some(test=>test.axis==="height");
 for(var parent=node.parentElement;parent;parent=parent.parentElement){var type=__geometryStyle(parent,"container-type");if(type!=="size"&&(type!=="inline-size"||needsHeight))continue;if(name&&!__geometryStyle(parent,"container-name").split(/\s+/).includes(name))continue;
  var frame=__flowFrame(parent);return tests.every(test=>{var actual=test.axis==="width"?frame.contentWidth:__flowHeight(parent)-frame.edges.top-frame.edges.bottom,wanted=__flowLength(test.value);return test.operator===">="?actual>=wanted:test.operator==="<="?actual<=wanted:test.operator===">"?actual>wanted:test.operator==="<"?actual<wanted:actual===wanted;});
 }return false;
}
`
