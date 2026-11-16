#!/usr/bin/env python3
"""Controlled URL-discovery smoke benchmark; no external target traffic.

Outputs raw results/configuration/version identifiers for independent review.
Not a comprehensive framework benchmark. Ports are dynamically allocated.
"""
import argparse
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from http.cookies import SimpleCookie
import hashlib
import json
import secrets
from pathlib import Path
import subprocess
import tempfile
import threading

import compare_tools
import url_metrics
import url_runtime_fixture as runtime_fixture
import url_framework_chain as framework_chain
import url_contract
PAGES = {
    '/runtime': runtime_fixture.INITIAL_PAGE,
    "/plain": '<html><body><a href="/detail">detail</a></body></html>',
    "/detail": '<html><body>detail</body></html>',
    "/spa": '''<html><body><div id="app"></div><script type="module" src="/entry.js"></script></body></html>''',
    "/entry.js": '''import('/lazy.js').then(m=>m.start());''',
    "/lazy.js": '''export function start(){ const p=['','api','lazy'].join('/'); fetch(p); history.pushState({},'', '/view'); }''',
    "/view": '<html><body>view</body></html>',
    "/interactive": '''<html><body><button onclick="fetch(['','api','click'].join('/'))">load</button>
        <form action="/submit" method="post"><input name="q"><button type="submit">search</button></form></body></html>''',
    "/button": '''<html><body><button onclick="fetch(['','api','click'].join('/')+'?source=button')">load</button></body></html>''',
    "/form": '''<html><body><form action="/submit?source=form" method="post"><input name="q"><button type="submit">search</button></form></body></html>''',
    "/hash": '''<html><body><script>location.hash='/tab';</script></body></html>''',
}
EXPECTED = {"plain": ["/plain", "/detail"],
            'runtime': runtime_fixture.EXPECTED,
            "spa": ["/spa", "/entry.js", "/lazy.js", "/api/lazy", "/view"],
            "interactive": ["/interactive", "/api/click", "/submit"],
            "button": ["/button", "/api/click?source=button"],
            "form": ["/form", "/submit?source=form"],
            "hash": ["/hash", "/hash#/tab"]}


def expectations(cases):
    result = {}
    for case, values in cases.items():
        result[case] = []
        for path in values:
            kind = ('route' if '#' in path or path in ('/view', runtime_fixture.ROUTE) or path.endswith('/child') and not path.startswith('/api/') else
                    'resource' if path.endswith('.js') else 'api' if path.startswith(('/api/', '/submit')) else 'page')
            result[case].append({'url': path, 'kind': kind,
                'method': '?' if kind == 'route' else 'POST' if path.startswith('/submit') else 'GET'})
    return result


def framework_cases(dist):
    cases = {}
    for framework in ['vue', 'react']:
        children = list((dist / 'chunks').glob(framework + '-child-*.js'))
        if not (dist / (framework + '.js')).is_file() or len(children) != 1:
            raise ValueError(f'build the pinned {framework} fixture first (npm ci && npm run build)')
        cases[framework] = ['/' + framework, '/' + framework + '/child',
            '/framework/' + framework + '.js', '/framework/chunks/' + children[0].name,
            '/api/' + framework + '/child?mode=lazy']
    return cases


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_GET(self):
        path = self.path.split('?', 1)[0]
        row = {'url': self.server.base_url + self.path, 'method': self.command,
               'source': 'fixture-observed', '_observed': True,
               'kind': 'api' if path.startswith(('/api/', '/submit')) else 'resource' if path.endswith('.js') else 'page'}
        body = PAGES.get(path)
        cookie = SimpleCookie()
        cookie.load(self.headers.get('Cookie', ''))
        document_id = cookie['fixture_document'].value if 'fixture_document' in cookie else ''
        set_document_cookie = False
        runtime_response = runtime_fixture.response(path, self.server.runtime_nonce)
        if runtime_response:
            body, content_type = runtime_response
        else:
            content_type = ('application/javascript' if path.endswith('.js') else
                            'application/json' if path.startswith('/api/') else 'text/html')
        if path in ('/vue', '/vue/child', '/react', '/react/child'):
            framework = path.split('/')[1]
            token, document_id = secrets.token_hex(16), secrets.token_hex(8)
            with self.server.observed_lock:
                self.server.framework_proofs[token] = (framework, document_id)
            delivered = '' if self.server.framework_negative_control else token
            proof_script = '<script>window.__frameworkProof=' + json.dumps(delivered) + ';</script>'
            set_document_cookie = True
            body = f'<html><body><div id="app"></div>{proof_script}<script type="module" src="/framework/{framework}.js"></script></body></html>'
        if path.startswith('/framework/') and self.server.framework_dir:
            root = self.server.framework_dir.resolve()
            asset = (root / path[len('/framework/'):]).resolve()
            if asset.is_relative_to(root) and asset.is_file():
                body = asset.read_text(encoding='utf-8')
        if path.startswith('/api/') or path == '/submit':
            body = '{}'
        status = 200 if body is not None else 404
        if path == runtime_fixture.API:
            row['proof_valid'] = self.headers.get('X-Runtime-Proof') == self.server.runtime_nonce
            if not row['proof_valid']:
                status = 403
        if path in ('/api/vue/child', '/api/react/child'):
            framework = path.split('/')[2]
            with self.server.observed_lock:
                proof = self.server.framework_proofs.get(self.headers.get('X-Framework-Proof'))
            row['proof_valid'] = bool(proof and proof == (framework, document_id))
            row['view_route'] = self.headers.get('X-View-Route', '')
            if not row['proof_valid']:
                status = 403
        row['document_id'] = document_id
        row.update(status=status, fetch_dest=self.headers.get('Sec-Fetch-Dest', ''),
                   referer=self.headers.get('Referer', ''))
        with self.server.observed_lock:
            self.server.observed.append(row)
        body = (body or 'not found').encode()
        self.send_response(status)
        self.send_header('Content-Type', content_type)
        self.send_header('Content-Length', str(len(body)))
        self.send_header('Cache-Control', 'no-store')
        if set_document_cookie:
            self.send_header('Set-Cookie', 'fixture_document=' + document_id + '; Path=/; SameSite=Lax')
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        self.rfile.read(int(self.headers.get('Content-Length', 0)))
        self.do_GET()


def run(args, server):
    out = prepare_output(args.output)
    base = f'http://127.0.0.1:{server.server_port}'
    server.base_url = base
    server.framework_dir = Path(args.framework_dir).resolve() if args.frameworks else None
    server.observed_lock = threading.Lock()
    server.observed = []
    server.runtime_nonce = secrets.token_hex(16)
    server.framework_proofs = {}
    server.framework_negative_control = args.framework_negative_control
    cases = dict(EXPECTED)
    if args.frameworks:
        build = url_contract.framework_build(server.framework_dir)
        cases.update(framework_cases(server.framework_dir))
    if args.cases:
        requested = args.cases.split(',')
        if any(case not in cases for case in requested):
            raise ValueError('unknown case: ' + args.cases)
        cases = {case: cases[case] for case in requested}
    detailed_expected = expectations(cases)
    chrome = str(Path(args.chrome).resolve()).replace('\\', '/')
    brow_config = out / 'brow.yaml'
    brow_config.write_text('browser_backend: chrome\nchrome_bin: ' + json.dumps(chrome) +
        '\nupstream_proxy: ""\nmitm:\n  per_session_ca: true\ntimeout:\n  task_ms: 45000\n', encoding='utf-8')
    owl_config = out / 'owl.yaml'
    owl_config.write_text('request:\n  timeout: 5s\n  target_timeout: 45s\n  retry: 0\nbrowser:\n  path: ' +
        json.dumps(chrome) + '\n  wait: 600ms\n  timeout: 40s\n  crawl_routes: true\n  max_routes: 20\n'
        '  crawl_timeout: 20s\nlimits:\n  max_depth: 3\n  max_resources: 100\n'
        'scope:\n  fetch_external_scripts: false\n  probe_external_endpoints: false\n'
        'output:\n  json: true\n  html: false\n', encoding='utf-8')
    manifest = {'schema_version': 4, 'fixture_revision': 2, 'target': base, 'expected': cases, 'detailed_expected': detailed_expected,
                'commands': [], 'versions': {}, 'frameworks': {}, 'fingerprints': {}, 'contract_details': {},
                'controls': {'runtime': args.runtime_negative_control, 'framework': args.framework_negative_control}}
    if args.frameworks:
        package = server.framework_dir.parent / 'package-lock.json'
        manifest['frameworks'] = {'lock_sha256': hashlib.sha256(package.read_bytes()).hexdigest(),
            'packages': json.loads(package.read_text(encoding='utf-8'))['packages']['']['dependencies']}
    for name, binary in [('basecrawler', args.basecrawler), ('browcrawler', args.browcrawler), ('jsowl', args.jsowl)]:
        binary = str(Path(binary).resolve())
        proc = subprocess.run([binary, '--version'], capture_output=True, text=True, encoding='utf-8', errors='replace')
        manifest['versions'][name] = {'version': proc.stdout + proc.stderr,
            'sha256': hashlib.sha256(Path(binary).read_bytes()).hexdigest()}
    for case, expected in cases.items():
        case_dir = out / case
        case_dir.mkdir(exist_ok=True)
        (case_dir / 'expected.json').write_text(json.dumps(expected), encoding='utf-8')
        (case_dir / 'expected-detailed.json').write_text(json.dumps(detailed_expected[case]), encoding='utf-8')
        target = base + '/' + case
        jobs = [
            ('basecrawler', [args.basecrawler, '-u', target, '-d', '3', '-c', '1', '-s', 'all',
                '--ct', '45s', '--scope', 'fqdn', '--no-robots', '--no-sitemap', '--no-fuzz',
                '--no-probe-openapi', '--no-testfill', '--discoveries', str(case_dir / 'base-discovered.jsonl'),
                '-o', str(case_dir / 'basecrawler.jsonl')]),
            ('browcrawler', [args.browcrawler, '--config', str(brow_config), '-u', target, '-d', '3',
                '--max-pages', '20', '--settle-ms', '600', '--interactions', '5', '--upstream', 'none',
                '--out', str(case_dir / 'traffic.jsonl'), '--discovered', str(case_dir / 'discovered.jsonl'),
                '--report', str(case_dir / 'brow-report.json')]),
        ]
        for mode in ['direct', 'browser']:
            command = [args.jsowl, '-c', str(owl_config), '-u', target, '-m', mode,
                       '-t', '1', '-o', str(case_dir / ('owl-' + mode))]
            if mode == 'browser':
                command += ['--aff', '--max-interactions', '5']
            jobs.append(('jsowl-' + mode, command))
        config_contract = {'brow': brow_config.read_text(encoding='utf-8').replace(json.dumps(chrome), '"{chrome}"'),
                           'owl': owl_config.read_text(encoding='utf-8').replace(json.dumps(chrome), '"{chrome}"')}
        fixture_hash = url_contract.fixtures(PAGES, Handler, [runtime_fixture, framework_chain],
                                            build if case in ('vue', 'react') else None)
        manifest['fingerprints'][case] = {'fixture': fixture_hash,
            'scan': url_contract.scan_contract(jobs, config_contract)}
        manifest['contract_details'][case] = {'configs': config_contract,
            'framework_build': build if case in ('vue', 'react') else None}
        if case == 'runtime' and args.runtime_negative_control:
            jobs[1][1].append('--no-runtime-route')
        for name, command in jobs:
            command[0] = str(Path(command[0]).resolve())
            with server.observed_lock:
                server.observed = []
                server.runtime_nonce = secrets.token_hex(16)
                server.framework_proofs = {}
            try:
                proc = subprocess.run(command, capture_output=True, timeout=100, cwd=out)
                code, log = proc.returncode, proc.stdout + proc.stderr
            except subprocess.TimeoutExpired as error:
                code, log = -1, (error.stdout or b'') + (error.stderr or b'') + b'\nBENCHMARK TIMEOUT'
            (case_dir / (name + '.log')).write_bytes(log)
            with server.observed_lock:
                journal = list(server.observed)
            (case_dir / (name + '-server.jsonl')).write_text(
                ''.join(json.dumps(row) + '\n' for row in journal), encoding='utf-8')
            manifest['commands'].append({'case': case, 'name': name, 'argv': command, 'exit': code})
            print(f'{case}/{name}: exit={code}', flush=True)
            (out / 'manifest.json').write_text(json.dumps(manifest, indent=2), encoding='utf-8')
    print(f'Raw results and manifest: {out}', flush=True)
    summary = summarize(out)
    (out / 'summary.json').write_text(json.dumps(summary, indent=2), encoding='utf-8')
    failed = any(case['failed_tools'] for case in summary.values())
    for case in {'runtime', 'vue', 'react'} & set(summary):
        failed = failed or not summary[case].get('runtime_chain', {}).get('browcrawler', {}).get('passed', False)
    if args.gate:
        import url_gate
        gate = url_gate.check(out, Path(args.gate), list(cases) if args.cases else None)
        (out / 'gate.json').write_text(json.dumps(gate, indent=2), encoding='utf-8')
        print(f"Gate: {gate['status']}", flush=True)
        failed = failed or gate['status'] != 'passed'
    return failed


def prepare_output(root):
    """Never reuse artifacts from an earlier invocation, even after a crash."""
    root = Path(root).resolve()
    root.mkdir(parents=True, exist_ok=True)
    return Path(tempfile.mkdtemp(prefix='run-', dir=root))


def summarize(out):
    """Do not convert startup failures or absent output into discovery misses."""
    manifest = url_contract.validate_manifest(json.loads((out / 'manifest.json').read_text(encoding='utf-8')))
    result = {}
    for case, expected in manifest['expected'].items():
        expected_paths = {item['path'] for item in url_metrics.expected_rows(expected, manifest['target'])}
        directory = out / case
        failed = {j['name'] for j in manifest['commands'] if j['case'] == case and j['exit'] != 0}
        scheduled = {j['name'] for j in manifest['commands'] if j['case'] == case}
        errors = {}
        populations = {}
        def read_rows(path):
            rows = compare_tools.load_basecrawler(path)
            return url_contract.validate_rows(rows)

        for tool, files in [('basecrawler', [('basecrawler', 'basecrawler.jsonl')]),
                            ('browcrawler', [('browcrawler_discovered', 'discovered.jsonl'),
                                             ('browcrawler_requests', 'traffic.jsonl')])]:
            if tool not in scheduled or tool in failed:
                continue
            try:
                loaded = {name: read_rows(directory / filename) for name, filename in files}
                populations.update(loaded)
            except (OSError, ValueError, TypeError) as error:
                failed.add(tool)
                errors[tool] = str(error)
        if all(n in populations for n in ['browcrawler_discovered', 'browcrawler_requests']):
            populations['browcrawler_combined'] = populations['browcrawler_discovered'] + populations['browcrawler_requests']
        if 'basecrawler' in populations and (manifest.get('schema_version', 1) >= 2 or
                                             (directory / 'base-discovered.jsonl').exists()):
            try:
                populations['basecrawler_evidence'] = read_rows(directory / 'base-discovered.jsonl')
                populations['basecrawler_combined'] = populations['basecrawler'] + populations['basecrawler_evidence']
            except (OSError, ValueError, TypeError) as error:
                failed.add('basecrawler')
                errors['basecrawler'] = str(error)
                for name in ('basecrawler', 'basecrawler_evidence', 'basecrawler_combined'):
                    populations.pop(name, None)
        for mode in ['direct', 'browser']:
            tool = 'jsowl-' + mode
            if tool not in scheduled or tool in failed:
                continue
            reports = list((directory / ('owl-' + mode)).glob('*/report.json'))
            try:
                if len(reports) != 1:
                    raise ValueError(f'expected exactly one report.json, found {len(reports)}')
                populations['jsowl_' + mode] = compare_tools.load_jsowl(reports[0])
            except (OSError, ValueError, TypeError) as error:
                failed.add(tool)
                errors[tool] = str(error)
        result[case] = {'failed_tools': sorted(failed), 'output_errors': errors, 'populations': {}}
        for name, rows in populations.items():
            found = {compare_tools.strip_query(edge[0]) for edge in
                     compare_tools.discovery_edges(rows, manifest['target'])}
            hits = found & expected_paths
            result[case]['populations'][name] = {'hits': len(hits), 'expected': len(expected_paths),
                'missing': sorted(expected_paths - found), 'paths': sorted(found)}
            # Legacy path count is retained for old runs; strict comparisons use
            # independently specified methods, query values, hash and categories.
            result[case]['populations'][name]['metrics'] = url_metrics.evaluate(rows,
                manifest.get('detailed_expected', {}).get(case, expected), manifest['target'])
        result[case]['server_observed'] = {}
        for job in (j for j in manifest['commands'] if j['case'] == case):
            path = directory / (job['name'] + '-server.jsonl')
            if job['name'] in failed:
                continue
            if path.exists() or manifest.get('schema_version', 1) >= 3:
                try:
                    journal = read_rows(path)
                    if any(not isinstance(row.get('method'), str) or not row.get('_observed') for row in journal):
                        raise ValueError('server journal must contain methods and explicit observed evidence')
                    result[case]['server_observed'][job['name']] = url_metrics.evaluate(journal,
                        manifest.get('detailed_expected', {}).get(case, expected), manifest['target'])
                except (OSError, ValueError, TypeError) as error:
                    failed.add(job['name'])
                    errors[job['name']] = 'server evidence: ' + str(error)
        if case == 'runtime':
            result[case]['runtime_chain'] = {}
            for name, population in [('browcrawler', 'browcrawler_discovered'), ('jsowl-browser', 'jsowl_browser')]:
                path = directory / (name + '-server.jsonl')
                if name not in failed and path.exists() and population in populations:
                    result[case]['runtime_chain'][name] = runtime_fixture.verify(populations[population], read_rows(path))
        if case in ('vue', 'react'):
            result[case]['runtime_chain'] = {}
            chunks = [p for p in expected if p.startswith('/framework/chunks/' + case + '-child-')]
            if len(chunks) != 1:
                raise ValueError('framework expectations must contain one child chunk')
            for name, population in [('browcrawler', 'browcrawler_discovered'), ('jsowl-browser', 'jsowl_browser')]:
                path = directory / (name + '-server.jsonl')
                if name not in failed and path.exists() and population in populations:
                    result[case]['runtime_chain'][name] = framework_chain.verify(case, chunks[0], populations[population], read_rows(path), manifest['target'])
        result[case]['failed_tools'] = sorted(failed)
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ['basecrawler', 'browcrawler', 'jsowl', 'chrome', 'output']:
        parser.add_argument('--' + name, required=True)
    parser.add_argument('--frameworks', action='store_true', help='include pinned Vue/React lazy-route fixtures')
    parser.add_argument('--framework-dir', default=str(Path(__file__).resolve().parent.parent / 'testdata/url-frameworks/dist'))
    parser.add_argument('--cases', help='comma-separated case names; default all enabled cases')
    parser.add_argument('--gate', help='check this run against a frozen URL regression baseline')
    parser.add_argument('--runtime-negative-control', action='store_true',
                        help='disable browcrawler runtime capture to verify the chain fails (expected nonzero exit)')
    parser.add_argument('--framework-negative-control', action='store_true',
                        help='withhold framework view proofs; URL hits must not make the chain pass')
    args = parser.parse_args()
    server = ThreadingHTTPServer(('127.0.0.1', 0), Handler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        failed = run(args, server)
    finally:
        server.shutdown()
        server.server_close()
    raise SystemExit(1 if failed else 0)


if __name__ == '__main__':
    main()
