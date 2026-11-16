import React, {useEffect} from 'react';
export function Component() {
  useEffect(() => { fetch('/api/react/child?mode=lazy'); }, []);
  return <section>React lazy child</section>;
}
