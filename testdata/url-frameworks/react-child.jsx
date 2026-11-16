import React, {useEffect} from 'react';
export function Component() {
  useEffect(() => { fetch('/api/react/child?mode=lazy', {headers: {'X-Framework-Proof': window.__frameworkProof || '', 'X-View-Route': window.location.pathname}}); }, []);
  return <section>React lazy child</section>;
}
