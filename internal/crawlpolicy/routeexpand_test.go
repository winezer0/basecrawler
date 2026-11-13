package crawlpolicy

import "testing"

func TestExpandRoutePath(t *testing.T) {
	cases := []struct {
		input   string
		want    string
		changed bool
	}{
		{"/user/:id", "/user/1", true},
		{"/user/:id/posts/:postId", "/user/1/posts/1", true},
		{"/files/*rest", "/files/index", true},
		{"/:lang(.*)", "", false},
		{"/plain/path", "", false},
		{"/", "", false},
	}
	for _, tc := range cases {
		got, changed := ExpandRoutePath(tc.input)
		if got != tc.want || changed != tc.changed {
			t.Errorf("ExpandRoutePath(%q) = (%q, %v), want (%q, %v)", tc.input, got, changed, tc.want, tc.changed)
		}
	}
}
