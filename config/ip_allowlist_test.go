package config

import "testing"

func TestIPAllowlistPolicy(t *testing.T) {
	for _, tc := range []struct {
		entry, client  string
		valid, allowed bool
	}{
		{"::1", "127.0.0.1", true, true},
		{"127.0.0.1", "0:0:0:0:0:0:0:1", true, true},
		{"192.0.2.1", "::FFFF:192.0.2.1", true, true},
		{"192.0.2.5/24", "0:0:0:0:0:ffff:192.0.2.1", true, true},
		{"::ffff:192.0.2.1", "192.0.2.1", true, true},
		{"2001:db8::1", "2001:db8::1", true, true},
		{"0.0.0.0/0", "2001:db8::1", true, false},
		{"192.0.2.0/24", "::ffff:192.0.2.9", true, true},
		{"192.0.2.1", "", true, false},
		{"::1/0", "192.0.2.1", false, false},
		{"192.0.2.0/24/0", "192.0.2.1", false, false},
		{" ", "192.0.2.1", false, false},
	} {
		p, err := CompileIPAllowlist([]string{tc.entry})
		if (err == nil) != tc.valid || p.Allows(tc.client) != tc.allowed {
			t.Errorf("entry %q client %q: valid=%t allowed=%t", tc.entry, tc.client, err == nil, p.Allows(tc.client))
		}
	}
}
