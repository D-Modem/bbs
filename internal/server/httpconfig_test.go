package server

import (
	"strings"
	"testing"
)

// TestHTTPProxyWarning: [http] on a loopback address without
// trusted_proxies gives a warning (a local proxy hides the callers'
// addresses); with trusted_proxies, or on another address, it does not.
func TestHTTPProxyWarning(t *testing.T) {
	const listen = "[listen telnet]\ntype = telnet\naddress = :2300\n"
	for _, tc := range []struct {
		http string
		warn bool
	}{
		{"address = 127.0.0.1:8080\ntls = no\n", true},
		{"address = [::1]:8080\ntls = no\n", true},
		{"address = 127.0.0.1:8080\ntls = no\ntrusted_proxies = 127.0.0.1\n", false},
		{"address = 192.0.2.1:8080\ntls = no\n", false},
	} {
		c, err := Parse([]byte(listen + "[http]\n" + tc.http))
		if err != nil {
			t.Fatalf("%q: %v", tc.http, err)
		}
		if got := strings.Contains(strings.Join(c.Warnings, "\n"), "trusted_proxies to the proxy"); got != tc.warn {
			t.Errorf("%q: warning %v, want %v: %q", tc.http, got, tc.warn, c.Warnings)
		}
	}
}

// TestAccountLockConfig: account_lock_failures and account_lock_time are
// read, and a lock longer than an hour is refused.
func TestAccountLockConfig(t *testing.T) {
	const listen = "[listen telnet]\ntype = telnet\naddress = :2300\n"
	c, err := Parse([]byte("[general]\naccount_lock_failures = 7\naccount_lock_time = 120\n" + listen))
	if err != nil {
		t.Fatal(err)
	}
	if c.Settings.AccountLockFails != 7 || c.Settings.AccountLockTime.Seconds() != 120 {
		t.Errorf("%d %v", c.Settings.AccountLockFails, c.Settings.AccountLockTime)
	}
	if _, err := Parse([]byte("[general]\naccount_lock_time = 7200\n" + listen)); err == nil {
		t.Error("a lock of two hours was taken")
	}
}
