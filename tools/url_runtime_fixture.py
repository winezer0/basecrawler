"""A runtime-only route whose view proves document -> chunk -> executed fetch."""
import json
import urllib.parse

ROUTE = '/runtime-view'
CHUNK = '/runtime-only.js'
API = '/api/runtime-only'
EXPECTED = ['/runtime', ROUTE, CHUNK, API]
INITIAL_PAGE = '''<html><body><main>runtime entry</main><script>
(async function(){
 const config=await(await fetch('/runtime-config')).json();
 history.pushState({},'',String.fromCharCode(...config.route));
})();
</script></body></html>'''


def response(path, nonce):
    if path == '/runtime-config':
        return json.dumps({'route': list(ROUTE.encode('ascii'))}), 'application/json'
    if path == ROUTE:
        return ('<html><body><main>runtime view</main><script>window.__runtimeProof=' +
                json.dumps(nonce) + ';</script><script src="' + CHUNK + '"></script></body></html>'), 'text/html'
    if path == CHUNK:
        return ("fetch(String.fromCharCode(" + ','.join(str(c) for c in API.encode('ascii')) +
                "),{headers:{'X-Runtime-Proof':window.__runtimeProof}});"), 'application/javascript'
    return None


def verify(discoveries, journal):
    """Require runtime evidence and ordered browser requests, not mere URL hits."""
    runtime = [r for r in discoveries if urllib.parse.urlsplit(r.get('url', '')).path == ROUTE and
               (r.get('source', '') == 'cdp-runtime' or
                ((r.get('source') or '').startswith('runtime-route:') and
                 urllib.parse.urlsplit(r.get('from', '')).path == '/runtime'))]
    navigation = [i for i, r in enumerate(journal) if urllib.parse.urlsplit(r['url']).path == ROUTE and
                  r.get('method') == 'GET' and r.get('fetch_dest') == 'document' and r.get('status') == 200]
    chunks = [i for i, r in enumerate(journal) if urllib.parse.urlsplit(r['url']).path == CHUNK and
              r.get('fetch_dest') == 'script' and r.get('status') == 200 and
              urllib.parse.urlsplit(r.get('referer', '')).path == ROUTE]
    apis = [i for i, r in enumerate(journal) if urllib.parse.urlsplit(r['url']).path == API and
            r.get('method') == 'GET' and r.get('proof_valid') and r.get('status') == 200 and
            urllib.parse.urlsplit(r.get('referer', '')).path == ROUTE]
    ordered = any(n < c < a for n in navigation for c in chunks for a in apis)
    stages = {'runtime_discovery': bool(runtime), 'document_navigation': bool(navigation),
              'lazy_chunk': bool(chunks), 'view_executed_api': bool(apis), 'ordered_requests': ordered}
    return {'passed': all(stages.values()), 'stages': stages}
