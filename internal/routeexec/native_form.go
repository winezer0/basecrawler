package routeexec

// Capture an observed, uncancelled native submit without sending it in the VM.
// Unsupported validation, encodings and controls remain explicit boundaries.
const nativeFormSubmitSrc = `
function __captureNativeForm(form,submitter){
 function unsupported(reason){if(typeof __reportEnvironmentGap==="function")__reportEnvironmentGap("form.native-submit",reason);}
 var method=submitter.hasAttribute("formmethod")?submitter.getAttribute("formmethod"):form.getAttribute("method");
 method=String(method||"get").toLowerCase();if(method==="dialog")return;
 method=method==="post"?"POST":"GET";
 var encoding=submitter.hasAttribute("formenctype")?submitter.getAttribute("formenctype"):form.getAttribute("enctype");
 if(method==="POST"&&encoding&&String(encoding).toLowerCase()!=="application/x-www-form-urlencoded"){unsupported("unsupported encoding");return;}
 if(submitter.localName==="input"&&String(submitter.getAttribute("type")).toLowerCase()==="image"){unsupported("image coordinates unavailable");return;}
 for(var node of form.ownerDocument.querySelectorAll("input,textarea,select")){
  var owner=node.getAttribute("form");if(owner!==null?(!form.id||owner!==form.id):node.closest("form")!==form)continue;
  if(node.disabled)continue;
  if(node.hasAttribute("required")||node.hasAttribute("pattern")||node.hasAttribute("minlength")||node.hasAttribute("maxlength")||
     node.localName==="input"&&!["text","hidden","password","search","tel","checkbox","radio","button","submit","reset"].includes(String(node.type||"text").toLowerCase())){
   unsupported("unverified constraint or control semantics");return;
  }
 }
 var pairs;
 try{pairs=Array.from(new FormData(form).entries());}catch(error){unsupported(String(error));return;}
 if(submitter.getAttribute("name"))pairs.push([submitter.getAttribute("name"),submitter.getAttribute("value")||""]);
 var normalize=value=>String(value).replace(/\r\n|\r|\n/g,"\r\n");
 var body=new URLSearchParams(pairs.map(pair=>[normalize(pair[0]),normalize(pair[1])])).toString();
 if(body.length>65536){unsupported("form body limit");return;}
 var raw=submitter.hasAttribute("formaction")?submitter.getAttribute("formaction"):form.getAttribute("action");
 var target;
 try{target=!raw||!String(raw).trim()?new URL(location.href):new URL(raw,document.baseURI||location.href);}catch(error){unsupported("invalid action");return;}
 if(target.protocol!=="http:"&&target.protocol!=="https:"){unsupported("unsupported action scheme");return;}
 target.hash="";
 if(method==="GET")target.search=body;
 var headers=method==="POST"?{"Content-Type":"application/x-www-form-urlencoded"}:{};
 var record=__captureRequest(method,target.href,headers);
 if(record&&method==="POST")record.RequestBody=body;
}
`
