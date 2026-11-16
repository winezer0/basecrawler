"""Shared validation and reproducible fixture/build fingerprints."""
import hashlib
import inspect
import json
from pathlib import Path
import re

FRAMEWORK_SOURCES = ('package.json', 'package-lock.json', 'build.mjs', 'vue.js', 'vue-child.js', 'react.jsx', 'react-child.jsx')


def digest(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True, separators=(',', ':')).encode()).hexdigest()


def file_hash(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def framework_build(dist):
    dist = Path(dist)
    stamp = json.loads((dist / 'build-contract.json').read_text(encoding='utf-8'))
    sources = {name: file_hash(dist.parent / name) for name in FRAMEWORK_SOURCES}
    assets = {p.relative_to(dist).as_posix(): file_hash(p) for p in sorted(dist.rglob('*.js'))}
    if stamp.get('sources') != sources or stamp.get('assets') != assets or not assets:
        raise ValueError('framework dist is stale or modified; run npm run build before benchmarking')
    return {'sources': sources, 'assets': assets}


def fixtures(pages, handler, modules, framework=None):
    data = {'pages': pages, 'handler': inspect.getsource(handler),
            'modules': {Path(m.__file__).name: file_hash(m.__file__) for m in modules}}
    if framework is not None:
        data['framework'] = framework
    return digest(data)


def scan_contract(jobs, configs):
    normalized = []
    for name, argv in jobs:
        values = [name]
        index = 1
        while index < len(argv):
            flag = argv[index]
            values.append(flag)
            if flag in ('-u', '-o', '--out', '--discovered', '--discoveries', '--report', '--config') or (name.startswith('jsowl-') and flag == '-c'):
                index += 1
                values.append('{target}' if flag == '-u' else '{path}')
            index += 1
        normalized.append(values)
    return digest({'commands': normalized, 'configs': configs})


def validate_manifest(value):
    if not isinstance(value, dict) or not isinstance(value.get('target'), str) or not isinstance(value.get('expected'), dict) or not value['expected']:
        raise ValueError('manifest requires target and nonempty expected cases')
    if type(value.get('schema_version', 1)) is not int:
        raise ValueError('manifest schema_version must be an integer')
    for case, rows in value['expected'].items():
        if not isinstance(case, str) or not case or not isinstance(rows, list) or not rows or any(not isinstance(r, (str, dict)) for r in rows):
            raise ValueError('invalid manifest expected case')
    commands = value.get('commands')
    if not isinstance(commands, list) or any(not isinstance(j, dict) or not isinstance(j.get('case'), str) or
            not isinstance(j.get('name'), str) or type(j.get('exit')) is not int for j in commands):
        raise ValueError('invalid manifest commands')
    if value.get('schema_version', 1) >= 4:
        if type(value.get('fixture_revision')) is not int or not isinstance(value.get('detailed_expected'), dict) or set(value['detailed_expected']) != set(value['expected']):
            raise ValueError('manifest requires complete typed expectations and fixture revision')
        if not isinstance(value.get('fingerprints'), dict) or set(value['fingerprints']) != set(value['expected']):
            raise ValueError('manifest requires fingerprints for every case')
        for fingerprints in value['fingerprints'].values():
            validate_fingerprints(fingerprints)
    return value


def validate_rows(rows):
    if not isinstance(rows, list):
        raise ValueError('URL records must be an array')
    for row in rows:
        if not isinstance(row, dict) or not isinstance(row.get('url'), str) or not row['url']:
            raise ValueError('URL records require a string url')
        for key in ('method', 'source', 'from', 'referer', 'source_url', 'kind', 'type', 'event', 'resource_type', 'fetch_dest', 'document_id', 'view_route'):
            value = row.get(key)
            if value is not None and not isinstance(value, str):
                raise ValueError(f'{key} must be a string or null')
        for key in ('status', 'status_code'):
            value = row.get(key)
            if value is not None and (type(value) is not int or value < 0 or value > 599):
                raise ValueError(f'{key} must be an HTTP status integer')
        for key in ('_observed', 'proof_valid'):
            if key in row and type(row[key]) is not bool:
                raise ValueError(f'{key} must be a boolean')
        headers = row.get('request_headers')
        if headers is not None:
            if not isinstance(headers, dict) or any(not isinstance(k, str) or
                not (isinstance(v, str) or isinstance(v, list) and all(isinstance(x, str) for x in v)) for k, v in headers.items()):
                raise ValueError('request_headers must map strings to strings or string arrays')
    return rows


def validate_fingerprints(value):
    if not isinstance(value, dict) or set(value) != {'fixture', 'scan'} or any(
            not isinstance(v, str) or re.fullmatch('[0-9a-f]{64}', v) is None for v in value.values()):
        raise ValueError('missing or invalid fixture/scan fingerprints')


def atomic_json(path, value):
    """Replace only after a complete, flushed write in the destination directory."""
    import os
    import tempfile
    path = Path(path)
    temporary = None
    try:
        with tempfile.NamedTemporaryFile(mode='w', encoding='utf-8', dir=path.parent,
                                         prefix=path.name + '.', suffix='.tmp', delete=False) as stream:
            temporary = Path(stream.name)
            json.dump(value, stream, ensure_ascii=False, indent=2)
            stream.write('\n')
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(temporary, path)
    finally:
        if temporary is not None and temporary.exists():
            temporary.unlink()
