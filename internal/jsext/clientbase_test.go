package jsext

import "testing"

func TestJoinBaseURL(t *testing.T) {
	cases := []struct {
		base, endpoint, want string
	}{
		{"https://api.example.test/v2/", "/users", "https://api.example.test/v2/users"},
		{"/api/v1", "/orders/3?include=items", "/api/v1/orders/3?include=items"},
		{"https://api.example.test/v2", "https://other.example.test/users", "https://other.example.test/users"},
		{"https://api.example.test/v2", "//cdn.example.test/app.js", "//cdn.example.test/app.js"},
	}
	for _, tc := range cases {
		if got := JoinBaseURL(tc.base, tc.endpoint); got != tc.want {
			t.Errorf("JoinBaseURL(%q, %q) = %q, want %q", tc.base, tc.endpoint, got, tc.want)
		}
	}
}
