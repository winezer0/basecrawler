"""Explicit URL identity, asset categories and request evidence for comparisons.

Unknown methods stay unknown. A source URL or history transition is never proof
of an HTTP request. Matching operates on in-origin HTTP URLs only.
"""
from collections import Counter
import urllib.parse as urlparse
from url_contract import validate_rows


def identity(raw, target):
    if not isinstance(raw, str):
        return None
    try:
        parsed = urlparse.urlsplit(raw)
        origin = urlparse.urlsplit(target)
        port = lambda u: u.port or (443 if u.scheme == 'https' else 80)
        if (parsed.scheme not in ('http', 'https') or parsed.scheme != origin.scheme or
                parsed.hostname != origin.hostname or port(parsed) != port(origin)):
            return None
        path = parsed.path or '/'
        if path == '/favicon.ico':
            return None
        query = urlparse.urlencode(sorted(urlparse.parse_qsl(parsed.query, keep_blank_values=True)))
        full = path + ('?' + query if query else '')
        return {'path': path, 'url': full + ('#' + parsed.fragment if parsed.fragment else ''),
                'query_keys': sorted(set(k for k, _ in urlparse.parse_qsl(parsed.query, keep_blank_values=True))),
                'fragment': parsed.fragment}
    except ValueError:
        return None


def category(row):
    kind = row.get('kind') or row.get('type') or ''
    source = row.get('source') or ''
    if kind == 'route' or source.startswith(('route:', 'bundle-route:', 'runtime-route:')):
        return 'route'
    if kind in ('chunk', 'resource') or source.startswith(('chunk:', 'bundle-chunk:')):
        return 'resource'
    if kind == 'api':
        return 'api'
    resource_type = row.get('resource_type') or kind
    if resource_type in ('script', 'javascript', 'stylesheet', 'image', 'font', 'css'):
        return 'resource'
    if resource_type in ('page', 'document', 'html'):
        return 'page'
    if source in ('seed', 'a', 'a@href', 'area@href'):
        return 'page'
    if source.startswith(('ast:', 'js-ast:', 'regex:', 'js')) or source in ('form', 'form@action'):
        return 'api_candidate'
    return 'unknown'


def observed(row):
    if '_observed' in row:
        return bool(row['_observed'])
    if row.get('event') == 'discovery':
        return False
    if 'request_headers' in row and row.get('method') != 'CONNECT' and not row.get('ws'):
        return True
    return bool(row.get('status') or row.get('status_code')) or row.get('source') == 'cdp'


def normalized(rows, target):
    validate_rows(rows)
    out = []
    for row in rows:
        item = identity(row.get('url'), target)
        if item is not None:
            out.append(dict(item, method=(row.get('method') or '?').upper(),
                kind=category(row), observed=observed(row), source=row.get('source') or 'unknown',
                parent=row.get('from') or row.get('referer') or row.get('source_url') or ''))
    return out


def expected_rows(expected, target):
    if not isinstance(expected, list):
        raise ValueError('expectations must be an array')
    rows = []
    for value in expected:
        if not isinstance(value, (str, dict)):
            raise ValueError('expectations must contain strings or URL records')
        row = {'url': value} if isinstance(value, str) else dict(value)
        validate_rows([row])
        row['url'] = urlparse.urljoin(target, row['url'])
        item = identity(row['url'], target)
        if item is None:
            raise ValueError(f'out-of-origin or invalid expectation: {value}')
        rows.append(dict(item, method=(row.get('method') or '?').upper(), kind=row.get('kind', 'unknown')))
    return rows


def evaluate(rows, expected, target):
    """Count all-found vs observed-only without collapsing query/hash/method."""
    actual = normalized(rows, target)
    wanted = expected_rows(expected, target)
    result = {'categories': dict(Counter(r['kind'] for r in actual)),
              'unknown_methods': sum(r['method'] == '?' for r in actual)}
    keys = {'path': lambda r: r['path'], 'url': lambda r: r['url'],
            'endpoint': lambda r: (r['method'], r['url']),
            'query_keys': lambda r: (r['method'], r['path'], tuple(r['query_keys']))}
    for population, subset in [('discovered', actual), ('observed', [r for r in actual if r['observed']])]:
        dimensions = {}
        for name, key in keys.items():
            eligible = [r for r in wanted if name in ('path', 'url') or r['method'] != '?']
            goal = {key(r) for r in eligible}
            found = {key(r) for r in subset}
            dimensions[name] = {'hits': len(found & goal), 'expected': len(goal),
                'missing': sorted(goal - found), 'extra': sorted(found - goal)}
        # Ground-truth categories come from the fixture, not inferred tool labels.
        dimensions['by_expected_kind'] = {}
        for kind in sorted({r['kind'] for r in wanted}):
            goal = {r['url'] for r in wanted if r['kind'] == kind}
            found = {r['url'] for r in subset}
            dimensions['by_expected_kind'][kind] = {'hits': len(goal & found), 'expected': len(goal),
                                                    'missing': sorted(goal - found)}
        result[population] = dimensions
    return result
