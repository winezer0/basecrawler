(function(doc) {
  const observed = doc.getElementById('observed');
  const facts = {
    observedInert: globalThis.__templateSentinel === undefined,
    observedLightChildren: observed.childNodes.length,
    observedContentChildren: observed.content.childNodes.length,
    observedHiddenFromDocument: doc.getElementById('observed-inner') === null,
    observedNestedOwner: observed.content.querySelector('template').content.ownerDocument === observed.content.ownerDocument,
  };
  globalThis.__templateSentinel = 0;
  const template = doc.createElement('template');
  template.innerHTML = '<a id="inside" href="child">Text</a><template id="nested"><b>Nested</b></template><script>globalThis.__templateSentinel=1</script>';
  const content = template.content;
  facts.templateInterface = template instanceof HTMLTemplateElement;
  facts.fragmentInterface = content instanceof DocumentFragment;
  facts.contentStable = template.content === content;
  facts.lightChildren = template.childNodes.length;
  facts.templateText = template.textContent;
  facts.contentElements = content.children.length;
  facts.contentParent = content.parentNode === null;
  facts.contentOwnerIsInert = content.ownerDocument !== doc && content.ownerDocument.defaultView === null;
  facts.inertURL = content.ownerDocument.URL;
  facts.contentDisconnected = !content.firstChild.isConnected;
  facts.contentScopedQuery = content.querySelector('#inside').textContent;
  facts.hiddenFromDocument = doc.querySelector('#inside') === null;
  facts.hiddenFromTemplateQuery = template.querySelector('#inside') === null;
  facts.nestedQueryIsolated = content.querySelector('b') === null;
  facts.nestedOwner = content.querySelector('template').content.ownerDocument === content.ownerDocument;
  const shallow = template.cloneNode(false), deep = template.cloneNode(true);
  facts.shallowContent = shallow.content.childNodes.length;
  facts.deepContent = deep.innerHTML === template.innerHTML && deep.content.firstChild !== content.firstChild;
  facts.deepOwner = deep.ownerDocument === doc && deep.content.ownerDocument === content.ownerDocument;
  const cloned = content.cloneNode(true);
  facts.fragmentCloneOwner = cloned.ownerDocument === content.ownerDocument;
  const imported = doc.importNode(content, true);
  facts.importOwner = imported.ownerDocument === doc && imported.firstChild.ownerDocument === doc;
  facts.importNestedOwner = imported.querySelector('template').content.ownerDocument === content.ownerDocument;
  imported.querySelector('script').remove();
  doc.getElementById('target').appendChild(imported);
  facts.fragmentDrained = imported.childNodes.length === 0;
  facts.insertedConnected = doc.getElementById('inside').isConnected;
  facts.insertedHref = doc.getElementById('inside').href;
  const inert = content.ownerDocument;
  facts.adoptIdentity = inert.adoptNode(deep) === deep && deep.ownerDocument === inert;
  facts.adoptContentOwner = deep.content.ownerDocument === inert;
  doc.adoptNode(deep);
  facts.adoptBackOwner = deep.ownerDocument === doc && deep.content.ownerDocument === inert;
  template.appendChild(doc.createTextNode('light'));
  template.innerHTML = '<i>replacement</i>';
  facts.innerHTMLKeepsLightChildren = template.textContent === 'light' && template.content.textContent === 'replacement';
  facts.templateSerialization = template.outerHTML;
  facts.scriptInert = globalThis.__templateSentinel === 0;
  let rejected = false;
  try { doc.importNode(doc, true); } catch (error) { rejected = error.name === 'NotSupportedError'; }
  facts.rejectDocumentImport = rejected;
  const section = doc.createElement('section');
  section.innerHTML = '<a>A</a><b>B</b><i>C</i>';
  const [a,b,c] = section.children;
  b.before(b,c);
  facts.beforeSelfAndSibling = section.innerHTML;
  a.after('text',b);
  facts.afterMovesSibling = section.innerHTML;
  c.replaceWith(c,'tail',a);
  facts.replaceWithSelfAndSibling = section.innerHTML;
  section.firstChild.before('lead');
  section.lastChild.replaceWith();
  facts.characterDataAndEmptyReplacement = section.innerHTML;
  const svgLink = doc.createElementNS('http://www.w3.org/2000/svg','a');
  facts.svgAnchorIdentity = svgLink instanceof SVGAElement && svgLink instanceof SVGGraphicsElement && !(doc.createElement('a') instanceof SVGAElement);
  svgLink.setAttributeNS('http://www.w3.org/1999/xlink','xlink:href','legacy');
  facts.svgAnchorLegacyHref = svgLink.href.baseVal;
  svgLink.setAttribute('href','modern');
  facts.svgAnchorHrefPrecedence = svgLink.href.baseVal;
  svgLink.href.baseVal = 'changed';
  svgLink.target.baseVal = '_blank';
  const svgCopy = svgLink.cloneNode(true);
  facts.svgAnchorClone = svgCopy instanceof SVGAElement && svgCopy.href.baseVal === 'changed' && svgCopy.target.baseVal === '_blank' && svgCopy.getAttributeNS('http://www.w3.org/1999/xlink','href') === 'legacy';
  return facts;
})
