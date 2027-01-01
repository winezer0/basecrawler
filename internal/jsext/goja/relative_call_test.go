package goja

import "testing"

func TestBareRelativeRequestContext(t *testing.T) {
	for _, tc := range []struct {
		source, target string
		want           bool
	}{
		{`fetch('api/top')`, "api/top", true},
		{`axios.get('api/direct')`, "api/direct", true},
		{`fetch('api/top',{headers:{Accept:'text/plain'}})`, "text/plain", false},
		{`const type='text/plain';console.log(type)`, "text/plain", false},
		{`const value='api/top'`, "api/top", false},
		{`fetch('api/has space')`, "api/has space", false},
	} {
		requests, err := Extract([]byte(tc.source))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, request := range requests {
			if request.URL == tc.target {
				found = true
			}
		}
		if found != tc.want {
			t.Errorf("source=%s found=%v want=%v requests=%+v", tc.source, found, tc.want, requests)
		}
	}
}
