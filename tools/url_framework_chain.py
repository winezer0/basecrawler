"""Proof of a real nested-framework document loading and executing its lazy view."""
from urllib.parse import urlsplit


def verify(framework, child_chunk, discoveries, journal, target):
    origin = urlsplit(target)
    route = '/' + framework + '/child'
    api = '/api/' + framework + '/child'

    def local(raw, path):
        url = urlsplit(raw or '')
        return url.scheme == origin.scheme and url.netloc == origin.netloc and url.path == path

    discovered = any(local(r.get('url'), route) for r in discoveries)
    navigations = [(i, r['document_id']) for i, r in enumerate(journal) if (local(r['url'], route) or local(r['url'], '/' + framework)) and
                   r.get('fetch_dest') == 'document' and r.get('method') == 'GET' and
                   r.get('status') == 200 and r.get('document_id')]
    chunks = [(i, r.get('document_id')) for i, r in enumerate(journal) if local(r['url'], child_chunk) and
              r.get('fetch_dest') == 'script' and r.get('status') == 200]
    apis = [(i, r.get('document_id')) for i, r in enumerate(journal) if local(r['url'], api) and
            r.get('method') == 'GET' and r.get('proof_valid') is True and r.get('status') == 200 and
            r.get('view_route') == route and local(r.get('referer'), route)]
    ordered = any(n < c < a and nd == cd == ad for n, nd in navigations for c, cd in chunks for a, ad in apis)
    stages = {'route_discovery': discovered, 'route_navigation': bool(apis),
              'lazy_chunk': bool(chunks), 'view_executed_api': bool(apis), 'ordered_requests': ordered}
    return {'passed': all(stages.values()), 'stages': stages}
