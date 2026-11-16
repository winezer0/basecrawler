import unittest

import url_metrics as m


class MetricsTests(unittest.TestCase):
    target = 'http://target.test'

    def test_query_and_hash_are_not_collapsed(self):
        rows = [{'url': self.target + '/search?q=a', 'method': 'GET'},
                {'url': self.target + '/app#/one', 'kind': 'route'}]
        expected = [{'url': '/search?q=b', 'method': 'GET'}, {'url': '/app#/two', 'kind': 'route'}]
        result = m.evaluate(rows, expected, self.target)['discovered']
        self.assertEqual(result['path']['hits'], 2)
        self.assertEqual(result['url']['hits'], 0)
        self.assertEqual(result['query_keys']['hits'], 1)

    def test_unknown_method_does_not_become_get(self):
        result = m.evaluate([{'url': self.target + '/api'}],
            [{'url': '/api', 'method': 'GET'}], self.target)
        self.assertEqual(result['unknown_methods'], 1)
        self.assertEqual(result['discovered']['url']['hits'], 1)
        self.assertEqual(result['discovered']['endpoint']['hits'], 0)

    def test_sources_are_not_requests(self):
        rows = [{'url': self.target + '/api', 'method': 'POST', 'event': 'discovery'},
                {'url': self.target + '/app#/tab', 'source': 'cdp-runtime'}]
        result = m.evaluate(rows, ['/api', '/app#/tab'], self.target)
        self.assertEqual(result['discovered']['url']['hits'], 2)
        self.assertEqual(result['observed']['url']['hits'], 0)
        rows[0]['request_headers'] = {}
        self.assertFalse(m.observed(rows[0]))

    def test_real_request_and_canonical_query(self):
        row = {'url': self.target + '/api?b=2&a=1', 'method': 'POST', 'request_headers': {}}
        result = m.evaluate([row], [{'url': '/api?a=1&b=2', 'method': 'POST', 'kind': 'api'}], self.target)
        self.assertEqual(result['observed']['endpoint']['hits'], 1)
        self.assertEqual(result['observed']['by_expected_kind']['api']['hits'], 1)
        self.assertIsNone(m.identity('https://target.test/api', self.target))
        self.assertIsNone(m.identity('http://other.test/api', self.target))


if __name__ == '__main__':
    unittest.main()
