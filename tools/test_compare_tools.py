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
