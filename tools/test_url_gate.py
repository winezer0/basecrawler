import copy
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import url_gate as gate
import url_runtime_fixture as runtime
import url_contract
import url_framework_chain


def write_json(path, value):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value), encoding='utf-8')


def write_rows(path, rows):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(''.join(json.dumps(row) + '\n' for row in rows), encoding='utf-8')


def make_run(root, target='http://127.0.0.1:1234'):
    expected = [{'url': '/plain', 'method': 'GET', 'kind': 'page'},
                {'url': '/known', 'method': 'GET', 'kind': 'page'}]
    write_json(root / 'manifest.json', {'schema_version': 4, 'fixture_revision': 2, 'target': target,
        'fingerprints': {'plain': {'fixture': 'a'*64, 'scan': 'b'*64}},
        'expected': {'plain': ['/plain', '/known']}, 'detailed_expected': {'plain': expected},
        'commands': [{'case': 'plain', 'name': t, 'exit': 0} for t in sorted(gate.TOOLS)]})
    request = {'url': target + '/plain', 'method': 'GET', 'status_code': 200, 'source': 'seed'}
    sources = [{'url': target + '/plain', 'method': 'GET', 'source': 'a@href', 'event': 'discovery',
                'referer': target + parent} for parent in ('/a', '/b')]
    write_rows(root / 'plain/basecrawler.jsonl', [request])
    write_rows(root / 'plain/base-discovered.jsonl', sources)
    write_rows(root / 'plain/discovered.jsonl', sources)
    write_rows(root / 'plain/traffic.jsonl', [request])
    for mode in ('direct', 'browser'):
        write_json(root / ('plain/owl-' + mode + '/one/report.json'),
                   {'endpoints': [], 'resources': [request]})
    for tool in gate.TOOLS:
        write_rows(root / ('plain/' + tool + '-server.jsonl'), [dict(request, _observed=True)])


class GateTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.before = self.root / 'before'
        self.after = self.root / 'after'
        make_run(self.before)
        make_run(self.after, 'http://127.0.0.1:5678')
        baseline, errors = gate.snapshot(self.before)
        self.assertEqual(errors, [])
        self.baseline = self.root / 'baseline.json'
        write_json(self.baseline, baseline)

    def test_dynamic_origin_and_extra_candidates_do_not_regress(self):
        with (self.after / 'plain/basecrawler.jsonl').open('a', encoding='utf-8') as stream:
            stream.write('{"url":"http://127.0.0.1:5678/extra","method":"GET"}\n')
        self.assertEqual(gate.check(self.after, self.baseline)['status'], 'passed')

    def test_incomplete_baseline_groups_and_dimensions_are_rejected(self):
        original = json.loads(self.baseline.read_text(encoding='utf-8'))
        for part in ('population', 'server', 'dimension', 'sources', 'count'):
            value = copy.deepcopy(original)
            data = value['cases']['plain']
            if part == 'population': data['populations'].pop('basecrawler_combined')
            if part == 'server': data['server_requests'].pop('basecrawler')
            if part == 'dimension': data['populations']['basecrawler_combined']['metrics'].pop('discovered.url')
            if part == 'sources': data['populations']['basecrawler_combined']['sources'] = [7]
            if part == 'count': data['populations']['basecrawler_combined']['metrics']['discovered.url']['hits'] = 99
            write_json(self.baseline, value)
            self.assertEqual(gate.check(self.after, self.baseline)['status'], 'invalid_configuration', part)

    def test_method_enrichment_preserves_parent_but_method_or_parent_loss_does_not(self):
        old = [gate.encoded(['/plain', '?', 'ast', '/a.js'])]
        known = [gate.encoded(['/plain', 'GET', 'ast', '/a.js'])]
        self.assertEqual(gate.compare_sources(old, known), ([], old))
        self.assertEqual(gate.compare_sources(known, old), (known, []))
        self.assertEqual(gate.compare_sources(old, [gate.encoded(['/plain', 'GET', 'ast', '/b.js'])]), (old, []))
        self.assertEqual(gate.compare_sources(known, [gate.encoded(['/plain', 'POST', 'ast', '/a.js'])]), (known, []))

    def test_method_enrichment_passes_and_is_reported(self):
        value = json.loads(self.baseline.read_text(encoding='utf-8'))
        sources = value['cases']['plain']['populations']['basecrawler_combined']['sources']
        value['cases']['plain']['populations']['basecrawler_combined']['sources'] = [
            gate.encoded([edge[0], '?', *edge[2:]]) for edge in map(json.loads, sources)]
        write_json(self.baseline, value)
        report = gate.check(self.after, self.baseline)
        self.assertEqual(report['status'], 'passed')
        self.assertTrue(report['enhancements'])

    def test_invalid_field_types_are_execution_failures(self):
        for field, value in [('method', 7), ('source', []), ('request_headers', []), ('_observed', 'true')]:
            make_run(self.after)
            write_rows(self.after / 'plain/basecrawler.jsonl', [{'url': 'http://127.0.0.1:1234/plain', field: value}])
            report = gate.check(self.after, self.baseline)
            self.assertEqual(report['status'], 'execution_failed', field)
            self.assertTrue(report['execution_errors'])

    def test_fingerprint_changes_are_configuration_changes(self):
        path = self.after / 'manifest.json'
        value = json.loads(path.read_text(encoding='utf-8'))
        value['fingerprints']['plain']['fixture'] = 'c'*64
        write_json(path, value)
        self.assertEqual(gate.check(self.after, self.baseline)['status'], 'invalid_configuration')

    def test_malformed_manifest_and_typed_expectation_do_not_crash(self):
        for mutation in ('top_level', 'commands', 'method', 'fingerprint'):
            make_run(self.after)
            path = self.after / 'manifest.json'
            value = json.loads(path.read_text(encoding='utf-8'))
            if mutation == 'top_level': value = []
            if mutation == 'commands': value['commands'] = [7]
            if mutation == 'method': value['detailed_expected']['plain'][0]['method'] = 7
            if mutation == 'fingerprint': value['fingerprints']['plain'] = {}
            write_json(path, value)
            self.assertEqual(gate.check(self.after, self.baseline)['status'], 'execution_failed', mutation)

    def test_failed_atomic_replace_preserves_existing_baseline(self):
        content = self.baseline.read_bytes()
        with patch('os.replace', side_effect=OSError('injected failure')):
            with self.assertRaises(OSError):
                url_contract.atomic_json(self.baseline, {'new': True})
        self.assertEqual(self.baseline.read_bytes(), content)
        self.assertEqual(list(self.root.glob('baseline.json.*.tmp')), [])

    def test_source_loss_is_visible_without_url_loss(self):
        path = self.after / 'plain/base-discovered.jsonl'
        path.write_text(path.read_text(encoding='utf-8').splitlines()[0] + '\n', encoding='utf-8')
        report = gate.check(self.after, self.baseline)
        self.assertEqual(report['status'], 'regressed')
        self.assertTrue(any('/sources:' in text for text in report['regressions']))
        self.assertFalse(any('/discovered.url:' in text for text in report['regressions']))

    def test_equal_hit_count_cannot_hide_replaced_url(self):
        for filename in ('basecrawler.jsonl', 'base-discovered.jsonl'):
            path = self.after / 'plain' / filename
            path.write_text(path.read_text(encoding='utf-8').replace('/plain', '/known'), encoding='utf-8')
        report = gate.check(self.after, self.baseline)
        self.assertEqual(report['status'], 'regressed')
        self.assertTrue(any('/discovered.url: lost' in text for text in report['regressions']))

    def test_method_loss_is_not_only_a_path_comparison(self):
        for filename in ('basecrawler.jsonl', 'base-discovered.jsonl'):
            path = self.after / 'plain' / filename
            rows = [json.loads(line) for line in path.read_text(encoding='utf-8').splitlines()]
            for row in rows:
                row.pop('method')
            write_rows(path, rows)
        report = gate.check(self.after, self.baseline)
        self.assertTrue(any('/discovered.endpoint: lost' in text for text in report['regressions']))

    def test_corrupt_output_is_an_execution_failure_not_zero_recall(self):
        (self.after / 'plain/traffic.jsonl').write_text('{', encoding='utf-8')
        report = gate.check(self.after, self.baseline)
        self.assertEqual(report['status'], 'execution_failed')
        self.assertTrue(report['execution_errors'])
        self.assertFalse(any('browcrawler_combined/discovered' in text for text in report['regressions']))

    def test_missing_server_journal_invalidates_evidence(self):
        (self.after / 'plain/basecrawler-server.jsonl').unlink()
        report = gate.check(self.after, self.baseline)
        self.assertEqual(report['status'], 'execution_failed')

    def test_corrupt_journal_and_nonzero_process_are_execution_failures(self):
        path = self.after / 'plain/basecrawler-server.jsonl'
        path.write_text('{', encoding='utf-8')
        self.assertEqual(gate.check(self.after, self.baseline)['status'], 'execution_failed')
        make_run(self.after)
        manifest_path = self.after / 'manifest.json'
        manifest = json.loads(manifest_path.read_text(encoding='utf-8'))
        manifest['commands'][0]['exit'] = 1
        write_json(manifest_path, manifest)
        self.assertEqual(gate.check(self.after, self.baseline)['status'], 'execution_failed')

    def test_duplicate_or_missing_tool_jobs_cannot_pass(self):
        path = self.after / 'manifest.json'
        manifest = json.loads(path.read_text(encoding='utf-8'))
        manifest['commands'].append(manifest['commands'][0])
        write_json(path, manifest)
        self.assertEqual(gate.check(self.after, self.baseline)['status'], 'execution_failed')

    def test_changed_expectations_are_configuration_errors(self):
        path = self.after / 'manifest.json'
        manifest = json.loads(path.read_text(encoding='utf-8'))
        manifest['detailed_expected']['plain'][0]['method'] = 'POST'
        write_json(path, manifest)
        self.assertEqual(gate.check(self.after, self.baseline)['status'], 'invalid_configuration')

    def test_partial_run_requires_explicit_subset(self):
        old = json.loads(self.baseline.read_text(encoding='utf-8'))
        old['cases']['other'] = copy.deepcopy(old['cases']['plain'])
        write_json(self.baseline, old)
        self.assertEqual(gate.check(self.after, self.baseline)['status'], 'invalid_configuration')
        self.assertEqual(gate.check(self.after, self.baseline, ['plain'])['status'], 'passed')

    def test_lost_query_or_hash_is_detected(self):
        for dimension in ('discovered.url', 'discovered.endpoint', 'discovered.query_keys'):
            with self.subTest(dimension=dimension):
                regressions = []
                gate.lost_metrics({dimension: {'expected': 1, 'missing': []}},
                    {dimension: {'expected': 1, 'missing': ['/app?q=x#/tab']}}, 'test', regressions)
                self.assertEqual(len(regressions), 1)


class RuntimeChainTests(unittest.TestCase):
    def setUp(self):
        self.sources = [{'url': 'http://t' + runtime.ROUTE, 'source': 'runtime-route:generic', 'from': 'http://t/runtime'}]
        self.rows = [
            {'url': 'http://t' + runtime.ROUTE, 'method': 'GET', 'status': 200, 'fetch_dest': 'document'},
            {'url': 'http://t' + runtime.CHUNK, 'method': 'GET', 'status': 200, 'fetch_dest': 'script', 'referer': 'http://t' + runtime.ROUTE},
            {'url': 'http://t' + runtime.API, 'method': 'GET', 'status': 200, 'proof_valid': True, 'referer': 'http://t' + runtime.ROUTE}]

    def test_complete_chain(self):
        self.assertTrue(runtime.verify(self.sources, self.rows)['passed'])

    def test_static_hits_history_only_and_invalid_proof_do_not_pass(self):
        self.assertFalse(runtime.verify(self.sources, [])['passed'])
        self.assertFalse(runtime.verify([dict(self.sources[0], source='ast')], self.rows)['passed'])
        self.assertFalse(runtime.verify([dict(self.sources[0], **{'from': 'http://t/runtime-view'})], self.rows)['passed'])
        for index, key, value in ((0, 'fetch_dest', ''), (1, 'referer', 'http://t/runtime'),
                                  (2, 'proof_valid', False), (2, 'status', 403)):
            rows = copy.deepcopy(self.rows)
            rows[index][key] = value
            self.assertFalse(runtime.verify(self.sources, rows)['passed'])
        self.assertFalse(runtime.verify(self.sources, self.rows[::-1])['passed'])

    def test_entry_does_not_expose_route_and_chunk_api_is_computed(self):
        self.assertNotIn(runtime.ROUTE, runtime.INITIAL_PAGE)
        self.assertNotIn(runtime.ROUTE, runtime.response('/runtime-config', 'secret')[0])
        self.assertNotIn(runtime.API, runtime.response(runtime.CHUNK, 'secret')[0])
        self.assertIn('secret', runtime.response(runtime.ROUTE, 'secret')[0])


class FrameworkChainTests(unittest.TestCase):
    def setUp(self):
        self.chunk = '/framework/chunks/vue-child-ABC.js'
        self.discoveries = [{'url': 'http://t/vue/child'}]
        self.rows = [
            {'url': 'http://t/vue', 'method': 'GET', 'status': 200, 'fetch_dest': 'document', 'document_id': 'one'},
            {'url': 'http://t' + self.chunk, 'method': 'GET', 'status': 200, 'fetch_dest': 'script', 'document_id': 'one'},
            {'url': 'http://t/api/vue/child?mode=lazy', 'method': 'GET', 'status': 200,
             'proof_valid': True, 'referer': 'http://t/vue/child', 'view_route': '/vue/child', 'document_id': 'one'}]

    def verify(self, rows=None, discoveries=None):
        return url_framework_chain.verify('vue', self.chunk, self.discoveries if discoveries is None else discoveries,
                                          self.rows if rows is None else rows, 'http://t')

    def test_client_route_and_document_navigation_are_both_supported(self):
        self.assertTrue(self.verify()['passed'])
        self.rows[0]['url'] = 'http://t/vue/child'
        self.assertTrue(self.verify()['passed'])

    def test_static_requests_wrong_route_and_cross_document_proof_do_not_pass(self):
        for index, key, value in ((1, 'fetch_dest', 'empty'), (2, 'proof_valid', False),
                                  (2, 'document_id', 'other'), (2, 'view_route', '/vue'),
                                  (2, 'referer', 'http://outside/vue/child'), (2, 'status', 403)):
            rows = copy.deepcopy(self.rows)
            rows[index][key] = value
            self.assertFalse(self.verify(rows)['passed'], (index, key))
        self.assertFalse(self.verify(self.rows[::-1])['passed'])
        self.assertFalse(self.verify(discoveries=[{'url': 'http://outside/vue/child'}])['passed'])


class ContractTests(unittest.TestCase):
    def test_empty_referer_header_is_an_unknown_parent(self):
        row = {'url': 'http://t/plain', 'request_headers': {'Referer': []}}
        url_contract.validate_rows([row])
        self.assertEqual(json.loads(gate.evidence([row], 'http://t', ['/plain'])[0])[-1], '')
        import compare_tools
        self.assertEqual(compare_tools.discovery_edges([row], 'http://t')[0][-1], '')

    def test_stale_source_and_modified_build_are_rejected(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            dist = root / 'dist'
            dist.mkdir()
            for name in url_contract.FRAMEWORK_SOURCES:
                (root / name).write_text(name, encoding='utf-8')
            asset = dist / 'vue.js'
            asset.write_text('original', encoding='utf-8')
            stamp = {'sources': {n: url_contract.file_hash(root / n) for n in url_contract.FRAMEWORK_SOURCES},
                     'assets': {'vue.js': url_contract.file_hash(asset)}}
            write_json(dist / 'build-contract.json', stamp)
            self.assertEqual(url_contract.framework_build(dist), stamp)
            asset.write_text('modified', encoding='utf-8')
            with self.assertRaises(ValueError): url_contract.framework_build(dist)
            asset.write_text('original', encoding='utf-8')
            (root / 'vue.js').write_text('changed source', encoding='utf-8')
            with self.assertRaises(ValueError): url_contract.framework_build(dist)

    def test_scan_flags_are_checked_but_paths_are_portable(self):
        def command(target, output, depth):
            return [('basecrawler', ['binary.exe', '-u', target, '-d', depth, '-o', output])]
        before = url_contract.scan_contract(command('http://t:1/plain', 'one', '3'), {})
        self.assertEqual(before, url_contract.scan_contract(command('http://t:2/plain', 'two', '3'), {}))
        self.assertNotEqual(before, url_contract.scan_contract(command('http://t:2/plain', 'two', '2'), {}))


if __name__ == '__main__':
    unittest.main()
