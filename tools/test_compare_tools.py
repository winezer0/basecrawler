import contextlib
import io
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

import compare_tools as c
import url_benchmark


class ComparisonTests(unittest.TestCase):
    def test_detailed_cli_accepts_typed_expectations(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / 'rows.jsonl').write_text('{"url":"http://t/api?q=1","method":"POST","event":"discovery"}\n', encoding='utf-8')
            (root / 'expected.json').write_text('[{"url":"/api?q=1","method":"POST","kind":"api"}]', encoding='utf-8')
            output = io.StringIO()
            with patch.object(sys, 'argv', ['compare', '--target', 'http://t', '--expected',
                    str(root / 'expected.json'), '--detailed', f"basecrawler={root / 'rows.jsonl'}"]), contextlib.redirect_stdout(output):
                c.main()
            text = output.getvalue()
            self.assertIn('"endpoint"', text)
            self.assertIn('"observed"', text)
            self.assertIn('"api"', text)

    def test_framework_manifest_uses_built_lazy_chunk_names(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / 'chunks').mkdir()
            with self.assertRaises(ValueError):
                url_benchmark.framework_cases(root)
            for framework in ('vue', 'react'):
                (root / (framework + '.js')).touch()
                (root / 'chunks' / (framework + '-child-ABC.js')).touch()
            cases = url_benchmark.framework_cases(root)
            self.assertIn('/framework/chunks/vue-child-ABC.js', cases['vue'])
            self.assertIn('/api/react/child?mode=lazy', cases['react'])
            self.assertEqual(len(cases['react']), 5)

    def test_missing_or_broken_required_source_evidence_invalidates_base(self):
        for content in (None, '{'):
            with self.subTest(content=content), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                (root / 'plain').mkdir()
                (root / 'plain/basecrawler.jsonl').write_text('{"url":"http://t/plain"}\n', encoding='utf-8')
                if content is not None:
                    (root / 'plain/base-discovered.jsonl').write_text(content, encoding='utf-8')
                (root / 'manifest.json').write_text(json.dumps({'schema_version': 2, 'target': 'http://t',
                    'expected': {'plain': ['/plain']}, 'commands': [
                        {'case': 'plain', 'name': 'basecrawler', 'exit': 0}]}), encoding='utf-8')
                summary = url_benchmark.summarize(root)['plain']
                self.assertEqual(summary['failed_tools'], ['basecrawler'])
                self.assertEqual(summary['populations'], {})

    def test_fixture_expectations_preserve_interaction_methods_and_hash(self):
        expected = url_benchmark.expectations(url_benchmark.EXPECTED)
        self.assertIn({'url': '/submit?source=form', 'method': 'POST', 'kind': 'api'}, expected['form'])
        self.assertIn({'url': '/hash#/tab', 'method': '?', 'kind': 'route'}, expected['hash'])
        self.assertNotEqual(expected['button'], expected['interactive'])

    def test_repeated_runs_have_isolated_directories(self):
        with tempfile.TemporaryDirectory() as directory:
            first = url_benchmark.prepare_output(directory)
            (first / 'old-report.json').write_text('{}', encoding='utf-8')
            second = url_benchmark.prepare_output(directory)
            self.assertNotEqual(first, second)
            self.assertFalse((second / 'old-report.json').exists())
            self.assertTrue((first / 'old-report.json').exists())

    def test_successful_process_with_invalid_results_is_failed(self):
        for problem in ['missing', 'duplicate', 'bad-json', 'bad-schema', 'bad-rows']:
            with self.subTest(problem=problem), tempfile.TemporaryDirectory() as directory:
                root = Path(directory)
                (root / 'manifest.json').write_text(json.dumps({'target': 'http://t',
                    'expected': {'plain': ['/plain']}, 'commands': [
                        {'case': 'plain', 'name': 'jsowl-direct', 'exit': 0}]}), encoding='utf-8')
                if problem != 'missing':
                    for index in range(2 if problem == 'duplicate' else 1):
                        folder = root / 'plain' / 'owl-direct' / str(index)
                        folder.mkdir(parents=True)
                        content = {'bad-json': '{', 'bad-schema': '{}',
                            'bad-rows': '{"endpoints":[false],"resources":[]}'}.get(problem,
                            '{"endpoints":[],"resources":[]}')
                        (folder / 'report.json').write_text(content, encoding='utf-8')
                summary = url_benchmark.summarize(root)['plain']
                self.assertEqual(summary['failed_tools'], ['jsowl-direct'])
                self.assertTrue(summary['output_errors']['jsowl-direct'])
                self.assertEqual(summary['populations'], {})

    def test_partial_browcrawler_output_does_not_count_as_valid_population(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / 'plain').mkdir()
            (root / 'plain' / 'discovered.jsonl').write_text('', encoding='utf-8')
            (root / 'manifest.json').write_text(json.dumps({'target': 'http://t',
                'expected': {'plain': ['/plain']}, 'commands': [
                    {'case': 'plain', 'name': 'browcrawler', 'exit': 0}]}), encoding='utf-8')
            summary = url_benchmark.summarize(root)['plain']
            self.assertEqual(summary['failed_tools'], ['browcrawler'])
            self.assertEqual(summary['populations'], {})

    def test_runtime_source_uses_referer_and_ignores_external_traffic(self):
        rows = [{"url": "http://t/api", "request_headers": {"Referer": ["http://t/page"]}},
                {"url": "https://outside.test/api", "request_headers": {}}]
        self.assertEqual(c.discovery_edges(rows, "http://t"),
                         [("/api", "?", "runtime-request", "http://t/page")])

    def test_failed_tool_is_not_reported_as_zero_recall(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / 'plain').mkdir()
            (root / 'manifest.json').write_text(json.dumps({'target': 'http://t',
                'expected': {'plain': ['/plain']}, 'commands': [
                    {'case': 'plain', 'name': 'browcrawler', 'exit': 1}]}), encoding='utf-8')
            summary = url_benchmark.summarize(root)['plain']
            self.assertEqual(summary['failed_tools'], ['browcrawler'])
            self.assertEqual(summary['populations'], {})

    def test_evidence_keeps_multiple_parents_and_unknown_method(self):
        rows = [{"url": "http://t/api", "source": "ast", "from": parent}
                for parent in ["http://t/a.js", "http://t/b.js"]]
        edges = c.discovery_edges(rows + rows, "http://t")
        self.assertEqual(len(edges), 2)
        self.assertEqual(edges[0][1], "?")
        self.assertEqual(c.discovery_edges(rows, "http://t", "route"), [])

    def test_jsowl_excludes_findings_and_preserves_source(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "report.json"
            path.write_text(json.dumps({"endpoints": [{"url": "http://t/api", "source": "ast",
                "source_url": "http://t/app.js"}], "resources": [{"url": "http://t/app.js"}],
                "findings": [{"value": "http://t/not-a-url-result"}]}), encoding="utf-8")
            rows = c.load_jsowl(path)
        self.assertEqual(len(rows), 2)
        self.assertEqual(rows[0]["from"], "http://t/app.js")

    def test_unique_count_and_known_expected_recall(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for name, urls in {"a": ["/shared", "/only-a"], "b": ["/shared"]}.items():
                (root / name).write_text("\n".join(json.dumps({"url": "http://t" + u}) for u in urls), encoding="utf-8")
            (root / "expected.json").write_text('["/shared", "/only-a", "/missing"]', encoding="utf-8")
            output = io.StringIO()
            with patch.object(sys, "argv", ["compare", "--target", "http://t", "--expected",
                    str(root / "expected.json"), f"basecrawler_a={root / 'a'}", f"basecrawler_b={root / 'b'}"]), contextlib.redirect_stdout(output):
                c.main()
            text = output.getvalue()
            self.assertIn("basecrawler_a: 1", text)
            self.assertIn("2/3 (66.7%)", text)
            self.assertNotIn("覆盖全站", text)


if __name__ == "__main__":
    unittest.main()
