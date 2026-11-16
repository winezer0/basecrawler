#!/usr/bin/env python3
"""Freeze/check controlled URL benchmark evidence; execution failures are separate."""
import argparse
import json
from pathlib import Path

import compare_tools
import url_benchmark
import url_metrics
import url_contract

TOOLS = {'basecrawler', 'browcrawler', 'jsowl-direct', 'jsowl-browser'}
POPULATIONS = ('basecrawler_combined', 'browcrawler_combined', 'jsowl_direct', 'jsowl_browser')
DIMENSIONS = {p + '.' + d for p in ('discovered', 'observed') for d in ('path', 'url', 'endpoint', 'query_keys')}
BROWSERS = {'browcrawler', 'jsowl-browser'}


def validate_baseline(value):
    if not isinstance(value, dict) or value.get('schema_version') != 2:
        raise ValueError('baseline schema_version must be 2; explicitly record a reviewed current run')
    cases = value.get('cases')
    if not isinstance(cases, dict) or not cases or type(value.get('fixture_revision')) is not int:
        raise ValueError('invalid baseline cases or fixture revision')
    if not isinstance(value.get('frameworks'), dict):
        raise ValueError('invalid framework metadata')
    for case, data in cases.items():
        if not isinstance(case, str) or not case or not isinstance(data, dict):
            raise ValueError('invalid baseline case')
        expected = data.get('expected')
        if not isinstance(expected, list) or not expected or any(not isinstance(r, dict) or
                set(r) != {'url', 'method', 'kind'} or any(not isinstance(v, str) or not v for v in r.values()) for r in expected):
            raise ValueError(f'{case}: invalid typed expectations')
        goal = hits(url_metrics.evaluate([], expected, 'http://fixture.test'))
        url_contract.validate_fingerprints(data.get('fingerprints'))
        if not isinstance(data.get('populations'), dict) or set(data['populations']) != set(POPULATIONS):
            raise ValueError(f'{case}: all four populations are required')
        if not isinstance(data.get('server_requests'), dict) or set(data['server_requests']) != TOOLS:
            raise ValueError(f'{case}: all four server request populations are required')
        for name, population in data['populations'].items():
            if not isinstance(population, dict) or set(population) != {'metrics', 'sources'}:
                raise ValueError(f'{case}/{name}: invalid population')
            validate_metrics(population['metrics'], goal)
            sources = population['sources']
            if not isinstance(sources, list) or any(not isinstance(s, str) for s in sources) or len(set(sources)) != len(sources):
                raise ValueError(f'{case}/{name}: invalid source edges')
            for source in sources:
                edge = json.loads(source)
                if not isinstance(edge, list) or len(edge) != 4 or any(not isinstance(x, str) for x in edge) or not edge[1] or edge[0] not in goal['discovered.url']['missing']:
                    raise ValueError(f'{case}/{name}: invalid source edge identity')
            found_urls = set(goal['discovered.url']['missing']) - set(population['metrics']['discovered.url']['missing'])
            if {json.loads(s)[0] for s in sources} != found_urls:
                raise ValueError(f'{case}/{name}: sources do not cover exactly the discovered expected URLs')
        for metrics in data['server_requests'].values():
            validate_metrics(metrics, goal)
        chains = data.get('runtime_chain')
        if not isinstance(chains, dict) or set(chains) != (BROWSERS if case in ('runtime', 'vue', 'react') else set()):
            raise ValueError(f'{case}: missing or unexpected browser chain checks')
        stages = {'runtime_discovery', 'document_navigation', 'lazy_chunk', 'view_executed_api', 'ordered_requests'} if case == 'runtime' else {
            'route_discovery', 'route_navigation', 'lazy_chunk', 'view_executed_api', 'ordered_requests'}
        for chain in chains.values():
            if not isinstance(chain, dict) or set(chain) != {'passed', 'stages'} or not isinstance(chain['stages'], dict) or set(chain['stages']) != stages or any(
                    type(x) is not bool for x in [chain['passed'], *chain['stages'].values()]) or chain['passed'] != all(chain['stages'].values()):
                raise ValueError(f'{case}: invalid chain stages')


def validate_metrics(metrics, goal):
    if not isinstance(metrics, dict) or set(metrics) != DIMENSIONS:
        raise ValueError('all eight metric dimensions are required')
    for dimension, data in metrics.items():
        if not isinstance(data, dict) or set(data) != {'hits', 'expected', 'missing'} or type(data['hits']) is not int or type(data['expected']) is not int or not isinstance(data['missing'], list):
            raise ValueError('invalid metric counts or missing identities')
        missing = list(map(encoded, data['missing']))
        allowed = set(map(encoded, goal[dimension]['missing']))
        if data['expected'] != goal[dimension]['expected'] or len(set(missing)) != len(missing) or not set(missing) <= allowed or data['hits'] != data['expected'] - len(missing):
            raise ValueError('metric counts/identities do not match typed expectations')


def compare_sources(before, after):
    """Unknown -> known method enriches the same parent/mechanism edge."""
    current = [json.loads(s) for s in after]
    lost, enhanced = [], []
    for source in before:
        old = json.loads(source)
        if source in after:
            continue
        if old[1] == '?' and any(row[0] == old[0] and row[2:] == old[2:] and row[1] != '?' for row in current):
            enhanced.append(source)
        else:
            lost.append(source)
    return lost, enhanced


def encoded(value):
    return json.dumps(value, sort_keys=True, ensure_ascii=False, separators=(',', ':'))


def rows_for(directory, name):
    if name == 'basecrawler_combined':
        return compare_tools.load_basecrawler(directory / 'basecrawler.jsonl') + compare_tools.load_basecrawler(directory / 'base-discovered.jsonl')
    if name == 'browcrawler_combined':
        return compare_tools.load_basecrawler(directory / 'discovered.jsonl') + compare_tools.load_basecrawler(directory / 'traffic.jsonl')
    mode = name.removeprefix('jsowl_')
    reports = list((directory / ('owl-' + mode)).glob('*/report.json'))
    if len(reports) != 1:
        raise ValueError(f'{name}: expected one report, found {len(reports)}')
    return compare_tools.load_jsowl(reports[0])


def evidence(rows, target, expected):
    wanted = {r['url'] for r in url_metrics.expected_rows(expected, target)}
    edges = set()
    for row in rows:
        identity = url_metrics.identity(row.get('url'), target)
        if identity is None or identity['url'] not in wanted:
            continue
        parent = row.get('from') or row.get('referer') or row.get('source_url') or ''
        if not parent:
            for key, value in (row.get('request_headers') or {}).items():
                if key.lower() == 'referer':
                    parent = (value[0] if value else '') if isinstance(value, list) else value
                    break
        normalized_parent = url_metrics.identity(parent, target)
        source = row.get('source') or ('runtime-request' if 'request_headers' in row else 'unknown')
        edges.add(encoded([identity['url'], (row.get('method') or '?').upper(), source,
                           normalized_parent['url'] if normalized_parent else parent]))
    return sorted(edges)


def hits(metrics):
    """Keep exact matched identities, so one lost URL cannot hide behind one new URL."""
    result = {}
    for population in ('discovered', 'observed'):
        for dimension, values in metrics[population].items():
            if dimension == 'by_expected_kind':
                continue
            result[population + '.' + dimension] = {key: values[key] for key in ('hits', 'expected', 'missing')}
    return result


def snapshot(run):
    run = Path(run)
    manifest = url_contract.validate_manifest(json.loads((run / 'manifest.json').read_text(encoding='utf-8')))
    if manifest.get('schema_version', 0) < 4 or not manifest.get('detailed_expected'):
        raise ValueError('gate requires benchmark schema_version >= 4 with fingerprints')
    summary = url_benchmark.summarize(run)  # Re-read raw outputs, never trust a stale summary.
    result = {'schema_version': 2, 'fixture_revision': manifest['fixture_revision'],
              'frameworks': manifest.get('frameworks', {}), 'cases': {},
              'provenance': {'run': run.name, 'versions': manifest.get('versions', {})}}
    errors = []
    for case, expected in manifest['detailed_expected'].items():
        fingerprints = manifest.get('fingerprints', {}).get(case)
        url_contract.validate_fingerprints(fingerprints)
        jobs = [j for j in manifest['commands'] if j['case'] == case]
        if {j['name'] for j in jobs} != TOOLS or len(jobs) != len(TOOLS):
            errors.append(f'{case}: missing or duplicate tool jobs')
        data = summary[case]
        if data['failed_tools']:
            errors.append(f"{case}: failed tools {data['failed_tools']}; {data['output_errors']}")
        populations = {}
        for name in POPULATIONS:
            if name not in data['populations']:
                errors.append(f'{case}/{name}: missing population')
                continue
            rows = rows_for(run / case, name)
            populations[name] = {'metrics': hits(data['populations'][name]['metrics']),
                                 'sources': evidence(rows, manifest['target'], expected)}
        server = {}
        for tool in sorted(TOOLS):
            path = run / case / (tool + '-server.jsonl')
            if not path.is_file() or tool not in data['server_observed']:
                errors.append(f'{case}/{tool}: missing server request evidence')
                continue
            server[tool] = hits(data['server_observed'][tool])
        chain = data.get('runtime_chain', {})
        result['cases'][case] = {'expected': expected, 'populations': populations,
                                 'server_requests': server, 'runtime_chain': chain,
                                 'failed_tools': data['failed_tools']}
        result['cases'][case]['fingerprints'] = fingerprints
    if set(manifest['expected']) != set(result['cases']):
        errors.append('expected cases and typed expectations do not match')
    return result, errors


def lost_metrics(before, after, prefix, regressions):
    for dimension, old in before.items():
        new = after.get(dimension)
        if new is None or old['expected'] != new['expected']:
            regressions.append(prefix + '/' + dimension + ': expected identities changed or metric missing')
            continue
        lost = set(map(encoded, new['missing'])) - set(map(encoded, old['missing']))
        if lost:
            regressions.append(prefix + '/' + dimension + ': lost ' + ', '.join(sorted(lost)))


def check(run, baseline, cases=None):
    report = {'status': 'passed', 'execution_errors': [], 'configuration_errors': [], 'regressions': [], 'enhancements': []}
    try:
        old = json.loads(Path(baseline).read_text(encoding='utf-8'))
        validate_baseline(old)
        try:
            new, errors = snapshot(run)
        except (OSError, ValueError, TypeError, KeyError) as error:
            report['execution_errors'].append(str(error))
            report['status'] = 'execution_failed'
            return report
        report['execution_errors'] = errors
        chosen = set(cases) if cases is not None else set(old['cases'])
        if not chosen or not chosen <= set(old['cases']) or set(new['cases']) != chosen:
            report['configuration_errors'].append('case set mismatch; partial runs require explicit --cases matching the baseline subset')
        if old['fixture_revision'] != new['fixture_revision'] or (
                chosen & {'vue', 'react'} and old['frameworks'] != new['frameworks']):
            report['configuration_errors'].append('fixture revision or framework dependency lock changed; review and explicitly record a new baseline')
        for case in sorted(chosen & set(old['cases']) & set(new['cases'])):
            before, after = old['cases'][case], new['cases'][case]
            if before['fingerprints'] != after['fingerprints']:
                report['configuration_errors'].append(case + ': fixture/build contents or effective scan settings changed')
                continue
            if before['expected'] != after['expected']:
                report['configuration_errors'].append(case + ': expected URL/method/category definitions changed')
                continue
            for name, values in before['populations'].items():
                if name not in after['populations']:
                    continue  # Already classified as an execution failure.
                current = after['populations'][name]
                prefix = case + '/' + name
                lost_metrics(values['metrics'], current['metrics'], prefix, report['regressions'])
                lost, enhanced = compare_sources(values['sources'], current['sources'])
                if enhanced:
                    report['enhancements'].append(prefix + '/sources: method enriched for ' + ', '.join(sorted(enhanced)))
                if lost:
                    report['regressions'].append(prefix + '/sources: lost ' + ', '.join(sorted(lost)))
            for name, values in before['server_requests'].items():
                if name in after['server_requests']:
                    lost_metrics(values, after['server_requests'][name], case + '/' + name + '/server', report['regressions'])
            for name, chain in before['runtime_chain'].items():
                if name in after.get('failed_tools', []):
                    continue
                current = after['runtime_chain'].get(name, {})
                for stage, passed in chain['stages'].items():
                    if passed and not current.get('stages', {}).get(stage):
                        report['regressions'].append(case + '/' + name + '/chain: lost ' + stage)
            if case in ('runtime', 'vue', 'react') and 'browcrawler' not in after.get('failed_tools', []) and not after['runtime_chain'].get('browcrawler', {}).get('passed'):
                report['regressions'].append(case + '/browcrawler: required route-to-view request chain is incomplete')
    except (OSError, ValueError, TypeError, KeyError) as error:
        report['configuration_errors'].append(str(error))
    if report['configuration_errors']:
        report['status'] = 'invalid_configuration'
    elif report['execution_errors']:
        report['status'] = 'execution_failed'
    elif report['regressions']:
        report['status'] = 'regressed'
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('run', type=Path)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument('--record', type=Path, help='explicitly freeze reviewed successful results')
    mode.add_argument('--baseline', type=Path)
    parser.add_argument('--cases', help='explicit baseline subset for a selected-case run')
    args = parser.parse_args()
    if args.record:
        try:
            baseline, errors = snapshot(args.run)
            manifest = json.loads((args.run / 'manifest.json').read_text(encoding='utf-8'))
            if any(manifest.get('controls', {}).values()):
                errors.append('negative-control runs cannot be recorded as the normal baseline')
            for case in {'runtime', 'vue', 'react'} & set(baseline['cases']):
                if not baseline['cases'][case]['runtime_chain'].get('browcrawler', {}).get('passed'):
                    errors.append(case + '/browcrawler: cannot freeze an incomplete route-to-view request chain')
            if errors:
                raise ValueError('; '.join(errors))
            validate_baseline(baseline)
            url_contract.atomic_json(args.record, baseline)
        except (OSError, ValueError, TypeError, KeyError) as error:
            parser.exit(1, f'Cannot record baseline: {error}\n')
        print(f'Baseline recorded: {args.record}')
        return
    report = check(args.run, args.baseline, args.cases.split(',') if args.cases else None)
    print(json.dumps(report, ensure_ascii=False, indent=2))
    raise SystemExit(0 if report['status'] == 'passed' else 1)


if __name__ == '__main__':
    main()
