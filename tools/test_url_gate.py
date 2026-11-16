import copy
import json
from pathlib import Path
import tempfile
import unittest

import url_gate as gate
import url_runtime_fixture as runtime


def write_json(path, value):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(value), encoding='utf-8')


def write_rows(path, rows):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(''.join(json.dumps(row) + '\n' for row in rows), encoding='utf-8')


def make_run(root, target='http://127.0.0.1:1234'):
    expected = [{'url': '/plain', 'method': 'GET', 'kind': 'page'},
                {'url': '/known', 'method': 'GET', 'kind': 'page'}]
    write_json(root / 'manifest.json', {'schema_version': 3, 'fixture_revision': 1, 'target': target,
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


if __name__ == '__main__':
    unittest.main()
