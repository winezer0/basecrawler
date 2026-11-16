#!/usr/bin/env python3
"""Controlled URL-discovery smoke benchmark; no external target traffic.

Outputs raw results/configuration/version identifiers for independent review.
Not a comprehensive framework benchmark. Ports are dynamically allocated.
"""
import argparse
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile
import threading

import compare_tools
PAGES = {
    "/plain": '<html><body><a href="/detail">detail</a></body></html>',
    "/detail": '<html><body>detail</body></html>',
    "/spa": '''<html><body><div id="app"></div><script type="module" src="/entry.js"></script></body></html>''',
    "/entry.js": '''import('/lazy.js').then(m=>m.start());''',
    "/lazy.js": '''export function start(){ const p=['','api','lazy'].join('/'); fetch(p); history.pushState({},'', '/view'); }''',
    "/view": '<html><body>view</body></html>',
    "/interactive": '''<html><body><button onclick="fetch(['','api','click'].join('/'))">load</button>
        <form action="/submit" method="post"><input name="q"><button type="submit">search</button></form></body></html>''',
}
EXPECTED = {"plain": ["/plain", "/detail"],
            "spa": ["/spa", "/entry.js", "/lazy.js", "/api/lazy", "/view"],
            "interactive": ["/interactive", "/api/click", "/submit"]}


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_GET(self):
        path = self.path.split('?', 1)[0]
        body = PAGES.get(path)
        if path.startswith('/api/') or path == '/submit':
            body = '{}'
        status = 200 if body is not None else 404
        body = (body or 'not found').encode()
        self.send_response(status)
        self.send_header('Content-Type', 'application/javascript' if path.endswith('.js') else
                         'application/json' if path.startswith('/api/') else 'text/html')
        self.send_header('Content-Length', str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        self.rfile.read(int(self.headers.get('Content-Length', 0)))
        self.do_GET()


def run(args, server):
    out = prepare_output(args.output)
    base = f'http://127.0.0.1:{server.server_port}'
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
    manifest = {'target': base, 'expected': EXPECTED, 'commands': [], 'versions': {}}
    for name, binary in [('basecrawler', args.basecrawler), ('browcrawler', args.browcrawler), ('jsowl', args.jsowl)]:
        binary = str(Path(binary).resolve())
        proc = subprocess.run([binary, '--version'], capture_output=True, text=True, encoding='utf-8', errors='replace')
        manifest['versions'][name] = {'version': proc.stdout + proc.stderr,
            'sha256': hashlib.sha256(Path(binary).read_bytes()).hexdigest()}
    for case, expected in EXPECTED.items():
        case_dir = out / case
        case_dir.mkdir(exist_ok=True)
        (case_dir / 'expected.json').write_text(json.dumps(expected), encoding='utf-8')
        target = base + '/' + case
        jobs = [
            ('basecrawler', [args.basecrawler, '-u', target, '-d', '3', '-c', '1', '-s', 'all',
                '--ct', '45s', '--scope', 'fqdn', '--no-robots', '--no-sitemap', '--no-fuzz',
                '--no-probe-openapi', '--no-testfill', '-o', str(case_dir / 'basecrawler.jsonl')]),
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
        for name, command in jobs:
            command[0] = str(Path(command[0]).resolve())
            try:
                proc = subprocess.run(command, capture_output=True, timeout=100)
                code, log = proc.returncode, proc.stdout + proc.stderr
            except subprocess.TimeoutExpired as error:
                code, log = -1, (error.stdout or b'') + (error.stderr or b'') + b'\nBENCHMARK TIMEOUT'
            (case_dir / (name + '.log')).write_bytes(log)
            manifest['commands'].append({'case': case, 'name': name, 'argv': command, 'exit': code})
            print(f'{case}/{name}: exit={code}', flush=True)
            (out / 'manifest.json').write_text(json.dumps(manifest, indent=2), encoding='utf-8')
    print(f'Raw results and manifest: {out}', flush=True)
    summary = summarize(out)
    (out / 'summary.json').write_text(json.dumps(summary, indent=2), encoding='utf-8')
    return any(case['failed_tools'] for case in summary.values())


def prepare_output(root):
    """Never reuse artifacts from an earlier invocation, even after a crash."""
    root = Path(root).resolve()
    root.mkdir(parents=True, exist_ok=True)
    return Path(tempfile.mkdtemp(prefix='run-', dir=root))


def summarize(out):
    """Do not convert startup failures or absent output into discovery misses."""
    manifest = json.loads((out / 'manifest.json').read_text(encoding='utf-8'))
    result = {}
    for case, expected in manifest['expected'].items():
        directory = out / case
        failed = {j['name'] for j in manifest['commands'] if j['case'] == case and j['exit'] != 0}
        scheduled = {j['name'] for j in manifest['commands'] if j['case'] == case}
        errors = {}
        populations = {}
        def read_rows(path):
            rows = compare_tools.load_basecrawler(path)
            if any(not isinstance(row, dict) or not isinstance(row.get('url'), str) for row in rows):
                raise ValueError('expected JSONL records with string url fields')
            return rows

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
            hits = found & set(expected)
            result[case]['populations'][name] = {'hits': len(hits), 'expected': len(expected),
                'missing': sorted(set(expected) - found), 'paths': sorted(found)}
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ['basecrawler', 'browcrawler', 'jsowl', 'chrome', 'output']:
        parser.add_argument('--' + name, required=True)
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
